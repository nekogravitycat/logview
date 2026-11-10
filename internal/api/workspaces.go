package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/nekogravitycat/logview/internal/apperr"
	"github.com/nekogravitycat/logview/internal/store"
)

func (s *Server) handleWorkspaceList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Workspaces.List()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"workspaces": list})
}

// handleWorkspaceGet returns JSON, or the TOML file with ?format=toml (export).
func (s *Server) handleWorkspaceGet(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if r.URL.Query().Get("format") == "toml" {
		b, err := s.Workspaces.Raw(name)
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/toml; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.toml"`)
		w.Write(b)
		return
	}
	m, err := s.Workspaces.Get(name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, m)
}

// handleWorkspacePut saves a workspace sent as JSON, or imports a TOML file
// sent as application/toml.
func (s *Server) handleWorkspacePut(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeErr(w, apperr.BadRequest("Workspace is too large."))
		return
	}
	var m map[string]any
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/toml") {
		m, err = store.DecodeTOML(b)
	} else {
		m, err = store.DecodeJSON(b)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.Workspaces.Put(r.PathValue("name"), m); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"name": r.PathValue("name")})
}

func (s *Server) handleWorkspaceDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Workspaces.Delete(r.PathValue("name")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{})
}

func (s *Server) handleWorkspaceRename(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To string `json:"to"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, apperr.BadRequest(`Body must be {"to": "<name>"}.`))
		return
	}
	if err := s.Workspaces.Rename(r.PathValue("name"), body.To); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"name": body.To})
}
