// Command logview serves a local web UI for viewing Docker container logs on
// this machine and on SSH hosts, merged on a single timeline.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"time"

	"github.com/nekogravitycat/logview/internal/api"
	"github.com/nekogravitycat/logview/internal/clock"
	"github.com/nekogravitycat/logview/internal/config"
	"github.com/nekogravitycat/logview/internal/docker"
	"github.com/nekogravitycat/logview/internal/hosts"
	"github.com/nekogravitycat/logview/internal/runner"
	"github.com/nekogravitycat/logview/internal/store"
	"github.com/nekogravitycat/logview/web"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "logview:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		cfgPath   = flag.String("config", "", "path to a config file (highest priority)")
		port      = flag.Int("port", -1, "port to listen on (overrides config)")
		listen    = flag.String("listen", "", "address to listen on (default 127.0.0.1)")
		noOpen    = flag.Bool("no-open", false, "do not open a browser")
		devOrigin = flag.String("dev-origin", "", "extra allowed Origin for the Vite dev server, e.g. http://localhost:5173")
		verbose   = flag.Bool("v", false, "verbose logging")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("logview", version)
		return nil
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	required := map[string]bool{}
	if *cfgPath != "" {
		required[*cfgPath] = true
	}
	if p := os.Getenv("LOGVIEW_CONFIG"); p != "" {
		required[p] = true
	}
	cfg, used, err := config.Load(config.Sources(*cfgPath), required)
	if err != nil {
		return err
	}
	for _, p := range used {
		logger.Info("loaded config", "path", p)
	}
	if *port >= 0 {
		cfg.Server.Port = *port
	}
	if *listen != "" {
		cfg.Server.Listen = *listen
	}
	if *noOpen {
		cfg.Server.OpenBrowser = false
	}

	ip := net.ParseIP(cfg.Server.Listen)
	if cfg.Server.Listen != "localhost" && (ip == nil || !ip.IsLoopback()) {
		logger.Warn("listening on a non-loopback address: anyone who can reach it can read your container logs and drive SSH as you", "listen", cfg.Server.Listen)
	}

	ln, err := net.Listen("tcp", net.JoinHostPort(cfg.Server.Listen, strconv.Itoa(cfg.Server.Port)))
	if err != nil {
		return err
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port

	r := runner.NewExec()
	defer r.Close()
	dc := docker.New(r)
	hostList := func() []hosts.Host { return hosts.Load(cfg.Hosts) }
	clk := clock.New(func(ctx context.Context, id string) (time.Time, error) {
		for _, h := range hostList() {
			if h.ID == id {
				return dc.DaemonTime(ctx, h.Target)
			}
		}
		return time.Time{}, errors.New("unknown host")
	})

	srv := &api.Server{
		Cfg: cfg, Docker: dc, Clock: clk, Hosts: hostList,
		Static: web.FS(), Port: actualPort, Log: logger,
	}
	if dir := config.UserDir(); dir != "" {
		srv.Workspaces = &store.Store{Dir: filepath.Join(dir, "workspaces")}
	}
	if *devOrigin != "" {
		srv.AllowedOrigins = []string{*devOrigin}
	}
	if srv.Static == nil {
		logger.Warn("frontend not embedded; run `pnpm -C web build` before `go build`")
	}
	// Request contexts derive from base so shutdown cancels SSE streams and
	// their child processes immediately.
	base, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return base },
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/", actualPort)
	if ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
		url = fmt.Sprintf("http://%s/", net.JoinHostPort(ip.String(), strconv.Itoa(actualPort)))
	}
	logger.Info("logview listening", "url", url, "version", version)
	if cfg.Server.OpenBrowser {
		if err := runner.OpenBrowser(url); err != nil {
			logger.Warn("could not open a browser", "err", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- httpSrv.Serve(ln) }()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
	}
	cancelBase()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpSrv.Shutdown(shutdownCtx)
	httpSrv.Close()
	return nil
}
