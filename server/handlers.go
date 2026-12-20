package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// appView is a module as the API returns it. Config values can hold API keys,
// so they are only included for authenticated requests.
type appView struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Source       string          `json:"source"`
	StarFilePath string          `json:"starFilePath"`
	Config       json.RawMessage `json:"config"`
	HasConfig    bool            `json:"hasConfig"`
	Removable    bool            `json:"removable"`
	// Off: taken out of the rotation, so it only shows when asked for.
	Off bool `json:"off,omitempty"`
	// CodeURL is the app's source on GitHub at the commit installed, for
	// apps added from a repository.
	CodeURL string `json:"codeUrl,omitempty"`
}

type failedView struct {
	Module    appView   `json:"module"`
	Error     string    `json:"error"`
	Attempts  int       `json:"attempts"`
	NextRetry time.Time `json:"nextRetry"`
}

func view(m Module, showConfig bool) appView {
	v := appView{ID: m.ID, Name: m.Name, Source: m.Source, StarFilePath: m.StarFilePath, HasConfig: m.Config != nil, Removable: m.Removable}
	if showConfig {
		v.Config = m.Config
	}
	return v
}

func writeImage(w http.ResponseWriter, m Module, img []byte) {
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Content-Length", strconv.Itoa(len(img)))
	w.Header().Set("X-Star-Module", m.StarFilePath)
	w.Header().Set("X-App-Id", m.ID)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	s.setBrightnessHeader(w)
	// Anyone can call this, and each render runs an app: keep them apart.
	s.mu.Lock()
	now := time.Now()
	cur := s.current
	// With "idle when dark" set and the panel at 0%, nothing is run at all.
	early := cur != nil && (now.Sub(s.executedAt) < s.executeGap || s.darkLocked(false))
	if !early {
		s.executedAt = now
	}
	s.mu.Unlock()
	if early {
		writeImage(w, cur.Module, cur.Image)
		return
	}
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
		http.Error(w, "Couldn't render the next app.", http.StatusInternalServerError)
		return
	}
	writeImage(w, m, img)
}

// handleCurrent returns the frame last sent to the matrix, without advancing
// the rotation, so the dashboard can mirror the display.
func (s *Server) handleCurrent(w http.ResponseWriter, r *http.Request) {
	s.setBrightnessHeader(w)
	s.mu.Lock()
	cur := s.current
	// ?device=<id>: what that board has on it, where the server knows.
	if f := s.showingLocked(r.URL.Query().Get("device")); f != nil {
		cur = f
	}
	s.mu.Unlock()
	if cur == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("X-Rendered-At", cur.At.UTC().Format(time.RFC3339Nano))
	writeImage(w, cur.Module, cur.Image)
}

// codeLinks returns a lookup from app ID to the app's source on GitHub, at
// the commit it was installed from.
func (s *Server) codeLinks() func(id string) string {
	var sources []Source
	if s.store != nil {
		sources, _ = s.store.Sources()
	}
	return func(id string) string {
		for _, src := range sources {
			prefix := path.Join(githubDir, src.Owner, src.Repo) + "/"
			if rest, ok := strings.CutPrefix(id, prefix); ok && shaRe.MatchString(src.Commit) && validAppDir(rest) {
				return "https://github.com/" + src.Owner + "/" + src.Repo + "/blob/" + src.Commit + "/" + rest
			}
		}
		return ""
	}
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	show := s.auth.Authenticated(r)
	code := s.codeLinks()
	s.mu.Lock()
	out := make([]appView, 0, len(s.modules))
	for _, m := range s.modules {
		v := view(m, show)
		v.CodeURL = code(m.ID)
		v.Off = s.off[m.ID]
		out = append(out, v)
	}
	s.mu.Unlock()
	writeJSON(w, out)
}

// What an app printed when it failed can include its settings (an API key in
// a URL that couldn't be fetched, say), so only signed-in users are shown it.
const hiddenRenderError = "This app failed to render. Sign in to see why."

func (s *Server) renderError(r *http.Request, err error) string {
	if s.auth.Authenticated(r) {
		return err.Error()
	}
	return hiddenRenderError
}

func (s *Server) handleFailed(w http.ResponseWriter, r *http.Request) {
	show := s.auth.Authenticated(r)
	code := s.codeLinks()
	s.mu.Lock()
	out := make([]failedView, 0, len(s.failed))
	for _, f := range s.failed {
		v := view(f.Module, show)
		v.CodeURL = code(f.Module.ID)
		msg := f.Error
		if !show {
			msg = hiddenRenderError
		}
		out = append(out, failedView{Module: v, Error: msg, Attempts: f.Attempts, NextRetry: f.NextRetry})
	}
	s.mu.Unlock()
	writeJSON(w, out)
}

type statusView struct {
	InRotation      int          `json:"inRotation"`
	Failed          int          `json:"failed"`
	RenderTimeoutMs int64        `json:"renderTimeoutMs"`
	Current         *appView     `json:"current"`
	RenderedAt      *time.Time   `json:"renderedAt"`
	RenderMs        int64        `json:"renderMs"`
	Next            []appView    `json:"next"`
	CanInstall      bool         `json:"canInstall"`
	CanSaveConfig   bool         `json:"canSaveConfig"`
	Schedule        scheduleView `json:"schedule"`
	// Paused: a button is holding the rotation on the current app.
	Paused bool `json:"paused"`
	Auth   struct {
		Enabled       bool `json:"enabled"`
		Authenticated bool `json:"authenticated"`
	} `json:"auth"`
}

// handleStatus is everything the dashboard's overview needs in one request.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	show := s.auth.Authenticated(r)
	var st statusView
	st.RenderTimeoutMs = s.renderTimeout.Milliseconds()
	st.CanInstall = s.store != nil && s.github != nil
	st.CanSaveConfig = s.store != nil
	st.Auth.Enabled = s.auth.Enabled()
	st.Auth.Authenticated = show

	s.mu.Lock()
	st.InRotation = len(s.modules)
	for _, m := range s.modules {
		if s.off[m.ID] {
			st.InRotation--
		}
	}
	st.Failed = len(s.failed)
	if s.current != nil {
		v := view(s.current.Module, show)
		at := s.current.At
		st.Current, st.RenderedAt, st.RenderMs = &v, &at, s.current.Took.Milliseconds()
	}
	st.Next = []appView{}
	for i := 0; i < 2; i++ {
		if idx := s.nextEligibleLocked(i); idx >= 0 && (i == 0 || s.modules[idx].ID != st.Next[0].ID) {
			st.Next = append(st.Next, view(s.modules[idx], show))
		}
	}
	st.Schedule = s.scheduleLocked()
	st.Paused = s.paused
	s.mu.Unlock()
	writeJSON(w, st)
}

func (s *Server) moduleFromQuery(w http.ResponseWriter, r *http.Request) (Module, bool) {
	m, _, _, ok := s.lookup(r.URL.Query().Get("id"))
	if !ok {
		http.Error(w, errNotFound.Error(), http.StatusNotFound)
	}
	return m, ok
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	m, ok := s.moduleFromQuery(w, r)
	if !ok {
		return
	}
	// ?fresh=1 skips the cache; only signed-in users can force renders.
	fresh := r.URL.Query().Get("fresh") == "1" && s.auth.Authenticated(r)
	img, err := s.Preview(r.Context(), m, !fresh)
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, s.renderError(r, err), http.StatusUnprocessableEntity)
		}
		return
	}
	writeImage(w, m, img)
}

// readConfigBody reads a config (array or object of {id, value}) from the body.
func readConfigBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, []string, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		http.Error(w, "Config is too large.", http.StatusRequestEntityTooLarge)
		return nil, nil, false
	}
	args, err := configArgs(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, nil, false
	}
	var compact bytes.Buffer
	json.Compact(&compact, body)
	return json.RawMessage(compact.Bytes()), args, true
}

// handlePreviewWithConfig renders an app with unsaved config, for the live
// preview while editing.
func (s *Server) handlePreviewWithConfig(w http.ResponseWriter, r *http.Request) {
	m, ok := s.moduleFromQuery(w, r)
	if !ok {
		return
	}
	raw, args, ok := readConfigBody(w, r)
	if !ok {
		return
	}
	m.Config, m.args = raw, args
	img, err := s.Preview(r.Context(), m, false)
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		}
		return
	}
	writeImage(w, m, img)
}

func (s *Server) handleSchema(w http.ResponseWriter, r *http.Request) {
	m, ok := s.moduleFromQuery(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	cached, ok := s.schemas[m.ID]
	s.mu.Unlock()
	if !ok {
		select {
		case s.previewSem <- struct{}{}:
		case <-r.Context().Done():
			return
		}
		schema, err := s.renderer.Schema(r.Context(), m)
		<-s.previewSem
		if err != nil {
			if r.Context().Err() == nil {
				http.Error(w, s.renderError(r, err), http.StatusUnprocessableEntity)
			}
			return
		}
		cached = schema
		s.mu.Lock()
		s.schemas[m.ID] = schema
		s.mu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(cached)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	m, ok := s.moduleFromQuery(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if m.Config == nil {
		w.Write([]byte("[]"))
		return
	}
	w.Write(m.Config)
}

// handlePutConfig saves an app's config in the data directory. The app's own
// config.json is left alone; the saved copy takes precedence.
func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Saving config requires a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	m, ok := s.moduleFromQuery(w, r)
	if !ok {
		return
	}
	raw, args, ok := readConfigBody(w, r)
	if !ok {
		return
	}
	if err := s.store.SetOverride(m.ID, raw); err != nil {
		slog.Error("saving config", "module", m.ID, "err", err)
		http.Error(w, "Couldn't save config.", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	if i := s.indexOf(m.ID); i >= 0 {
		s.modules[i].Config, s.modules[i].args = raw, args
	}
	for i := range s.failed {
		if s.failed[i].Module.ID == m.ID {
			s.failed[i].Module.Config, s.failed[i].Module.args = raw, args
			s.failed[i].NextRetry = time.Time{} // new settings may fix it: retry soon
		}
	}
	delete(s.previews, m.ID)
	s.mu.Unlock()
	slog.Info("config saved", "module", m.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSkip(w http.ResponseWriter, r *http.Request) {
	device, ok := s.board(w, r.URL.Query().Get("device"))
	if !ok {
		return
	}
	m, _, err := s.renderNextNow(r.Context())
	if err == nil {
		// The board, or every board, fetches this frame straight away.
		s.mu.Lock()
		s.queueLocked(s.current, device)
		s.mu.Unlock()
		s.fetchNow(device)
	}
	switch {
	case errors.Is(err, errNoModules):
		http.Error(w, "No apps are available to play.", http.StatusConflict)
	case r.Context().Err() != nil:
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	default:
		writeJSON(w, view(m, true))
	}
}

func (s *Server) handleShow(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if _, inRotation, _, ok := s.lookup(id); !ok {
		http.Error(w, errNotFound.Error(), http.StatusNotFound)
		return
	} else if !inRotation {
		http.Error(w, "This app is currently failing. Rescan to try it again.", http.StatusConflict)
		return
	}
	device, ok := s.board(w, r.URL.Query().Get("device"))
	if !ok {
		return
	}
	m, err := s.Show(r.Context(), id, device)
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		}
		return
	}
	s.fetchNow(device) // paired devices fetch it straight away
	writeJSON(w, view(m, true))
}

func (s *Server) handleRescan(w http.ResponseWriter, r *http.Request) {
	if err := s.Rescan(); err != nil {
		slog.Error("rescan failed", "err", err)
		http.Error(w, "Couldn't scan for apps.", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	res := map[string]int{"inRotation": len(s.modules)}
	s.mu.Unlock()
	writeJSON(w, res)
}
