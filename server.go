package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
)

var errNoModules = errors.New("no star modules available to run")

// Server rotates through the discovered modules, rendering one per request.
type Server struct {
	dir      string
	renderer Renderer

	renderMu sync.Mutex // one render at a time keeps the rotation in order

	mu         sync.Mutex
	modules    []Module
	failed     []FailedModule
	index      int
	generation int // bumped on rescan, so a render that straddles one is discarded

	auth *Auth
}

func NewServer(dir string, r Renderer) (*Server, error) {
	s := &Server{dir: dir, renderer: r}
	if err := s.Rescan(); err != nil {
		return nil, err
	}
	return s, nil
}

// Rescan rediscovers modules and clears the failed list.
func (s *Server) Rescan() error {
	modules, err := FindModules(s.dir)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.modules = modules
	s.failed = nil
	s.index = 0
	s.generation++
	slog.Info("star_modules scanned", "dir", s.dir, "modules", len(modules))
	return nil
}

// RenderNext renders the next module in the rotation. A module that fails is
// moved to the failed list and the next one is tried, until one succeeds or
// none are left.
func (s *Server) RenderNext(ctx context.Context) (Module, []byte, error) {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	for {
		s.mu.Lock()
		if len(s.modules) == 0 {
			s.mu.Unlock()
			return Module{}, nil, errNoModules
		}
		if s.index >= len(s.modules) {
			s.index = 0
		}
		m, idx, gen := s.modules[s.index], s.index, s.generation
		s.mu.Unlock()

		img, err := s.renderer.Render(ctx, m)

		// The caller went away: not the module's fault, so don't mark it failed.
		if ctx.Err() != nil {
			return Module{}, nil, ctx.Err()
		}

		s.mu.Lock()
		if gen != s.generation {
			// A rescan replaced the list mid-render; start over on the new one.
			s.mu.Unlock()
			continue
		}
		if err == nil {
			s.index = (idx + 1) % len(s.modules)
			s.mu.Unlock()
			return m, img, nil
		}

		slog.Warn("module failed, removing from rotation", "module", m.StarFilePath, "err", err)
		s.modules = append(s.modules[:idx:idx], s.modules[idx+1:]...)
		s.failed = append(s.failed, FailedModule{Module: m, Error: err.Error()})
		// s.index now points at the module after the failed one.
		s.mu.Unlock()
	}
}

// Routes registers the API. Reads are open, so the display can poll without
// credentials; anything that changes state needs auth. Non-browser clients
// are unaffected by the cross-origin check, which only rejects state-changing
// requests a browser sends from another site.
func (s *Server) Routes(auth *Auth) http.Handler {
	s.auth = auth
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/apps/execute", s.handleExecute)
	mux.HandleFunc("GET /api/apps", s.handleApps)
	mux.HandleFunc("GET /api/apps/failed", s.handleFailed)
	mux.HandleFunc("GET /api/apps/{name}/schema", s.handleSchema)
	mux.HandleFunc("POST /api/apps/{name}/config", auth.Require(s.handleConfig))
	mux.HandleFunc("POST /api/rescan", auth.Require(s.handleRescan))
	mux.HandleFunc("POST /api/login", auth.handleLogin)
	mux.HandleFunc("POST /api/logout", auth.handleLogout)
	mux.HandleFunc("GET /api/session", auth.handleSession)
	return http.NewCrossOriginProtection().Handler(mux)
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	m, img, err := s.RenderNext(r.Context())
	switch {
	case errors.Is(err, errNoModules):
		slog.Warn(err.Error())
		w.WriteHeader(http.StatusNoContent)
		return
	case r.Context().Err() != nil:
		return // client disconnected
	case err != nil:
		slog.Error("executing star file", "err", err)
		http.Error(w, "Error executing starlark file.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Content-Length", strconv.Itoa(len(img)))
	w.Header().Set("X-Star-Module", m.StarFilePath)
	w.Write(img)
}

// appView is a module as the API returns it. Config values can hold API keys,
// so they are only included for authenticated requests.
type appView struct {
	StarFilePath string          `json:"starFilePath"`
	Config       json.RawMessage `json:"config"`
	HasConfig    bool            `json:"hasConfig"`
}

type failedView struct {
	Module appView `json:"module"`
	Error  string  `json:"error"`
}

func (s *Server) view(m Module, showConfig bool) appView {
	v := appView{StarFilePath: m.StarFilePath, HasConfig: m.Config != nil}
	if showConfig {
		v.Config = m.Config
	}
	return v
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	show := s.auth.Authenticated(r)
	s.mu.Lock()
	out := make([]appView, 0, len(s.modules))
	for _, m := range s.modules {
		out = append(out, s.view(m, show))
	}
	s.mu.Unlock()
	writeJSON(w, out)
}

func (s *Server) handleFailed(w http.ResponseWriter, r *http.Request) {
	show := s.auth.Authenticated(r)
	s.mu.Lock()
	out := make([]failedView, 0, len(s.failed))
	for _, f := range s.failed {
		out = append(out, failedView{Module: s.view(f.Module, show), Error: f.Error})
	}
	s.mu.Unlock()
	writeJSON(w, out)
}

// handleSchema is a placeholder, as in the Node version.
func (s *Server) handleSchema(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"foo": "bar"})
}

// handleConfig is a placeholder, as in the Node version: it accepts and
// ignores the posted config.
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleRescan(w http.ResponseWriter, r *http.Request) {
	if err := s.Rescan(); err != nil {
		slog.Error("rescan failed", "err", err)
		http.Error(w, "Error scanning star modules.", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("writing JSON response", "err", err)
	}
}
