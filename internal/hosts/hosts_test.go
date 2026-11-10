package hosts

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nekogravitycat/logview/internal/config"
)

func TestParseSSHConfig(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "conf.d"), 0o700)
	os.WriteFile(filepath.Join(dir, "conf.d", "a.conf"), []byte("Host included\n  HostName 10.0.0.1\n"), 0o600)
	src := `
# comment
Host web-1 web-2   # trailing comment
  HostName example.com
Host *
  User me
Host db-? !bad prod
host=lower
Host "quoted name"
Include conf.d/*.conf
Match host foo
  User x
Host web-1
`
	got := ParseSSHConfig(strings.NewReader(src), dir)
	want := []string{"web-1", "web-2", "prod", "lower", "quoted name", "included"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestBuild(t *testing.T) {
	cfg := map[string]config.Host{
		"b":     {Alias: "Bee", Group: "g", DockerCmd: "sudo docker"},
		"c":     {Hidden: true},
		"adhoc": {SSH: []string{"-p", "2222", "u@h"}, Order: -1},
		"ghost": {Alias: "no ssh, not in ssh config"},
	}
	list := Build([]string{"a", "b", "c"}, cfg)
	var ids []string
	for _, h := range list {
		ids = append(ids, h.ID)
	}
	if !reflect.DeepEqual(ids, []string{"adhoc", "local", "a", "b", "c"}) {
		t.Fatalf("order = %v", ids)
	}
	b := list[3]
	if b.Label != "Bee" || !reflect.DeepEqual(b.Target.DockerCmd, []string{"sudo", "docker"}) || b.Target.Alias != "b" {
		t.Errorf("b = %+v", b)
	}
	if !list[4].Hidden {
		t.Error("c should be hidden")
	}
	if !list[1].Target.Local {
		t.Error("local target")
	}
	if list[0].Source != "config" || len(list[0].Target.SSHArgs) != 3 {
		t.Errorf("adhoc = %+v", list[0])
	}
}
