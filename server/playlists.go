package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"
)

// A playlist is a named selection of apps. Choosing one on the dashboard
// limits the rotation to its apps until another is chosen ("all apps" is
// none). Routines still take over while they run, and their hidden apps stay
// hidden.

type Playlist struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Apps []string `json:"apps"`
	// Shuffle plays its apps in a random order instead of the library's.
	Shuffle bool `json:"shuffle,omitempty"`
}

type Playlists struct {
	Active string `json:"active"` // a playlist's ID, or "" for all apps
	// ShuffleAll is the shuffle option of "all apps", the playlist that is
	// always there.
	ShuffleAll bool       `json:"shuffleAll,omitempty"`
	Playlists  []Playlist `json:"playlists"`
}

const (
	playlistsFn     = "playlists.json"
	maxPlaylists    = 50
	maxPlaylistApps = 200
)

func (p *Playlist) validate() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 60 {
		return errors.New("Enter a playlist name (up to 60 characters).")
	}
	if len(p.Apps) == 0 {
		return errors.New("Select at least one app.")
	}
	if len(p.Apps) > maxPlaylistApps {
		return fmt.Errorf("A playlist can have up to %d apps.", maxPlaylistApps)
	}
	seen := map[string]bool{}
	apps := p.Apps[:0]
	for _, id := range p.Apps {
		if id == "" || len(id) > 500 {
			return errors.New("Invalid app ID.")
		}
		if !seen[id] {
			seen[id] = true
			apps = append(apps, id)
		}
	}
	p.Apps = apps
	return nil
}

// routinesLocked is the routines as the schedule uses them: one that plays a
// playlist gets that playlist's apps. Caller holds s.mu.
func (s *Server) routinesLocked() []Routine {
	out := slices.Clone(s.routines)
	for i, r := range out {
		if r.Playlist == "" {
			continue
		}
		out[i].Apps = nil
		if j := slices.IndexFunc(s.playlists.Playlists, func(p Playlist) bool { return p.ID == r.Playlist }); j >= 0 {
			out[i].Apps = s.playlists.Playlists[j].Apps
		}
	}
	return out
}

// activePlaylistLocked is the chosen playlist, if any. Caller holds s.mu.
func (s *Server) activePlaylistLocked() *Playlist {
	if s.playlists.Active == "" {
		return nil
	}
	i := slices.IndexFunc(s.playlists.Playlists, func(p Playlist) bool { return p.ID == s.playlists.Active })
	if i < 0 {
		return nil
	}
	return &s.playlists.Playlists[i]
}

func (s *Store) Playlists() (Playlists, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var p Playlists
	return p, s.readJSON(playlistsFn, &p)
}

func (s *Store) SavePlaylists(p Playlists) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(playlistsFn, p)
}

func (s *Server) handlePlaylists(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p := Playlists{Active: s.playlists.Active, ShuffleAll: s.playlists.ShuffleAll, Playlists: slices.Clone(s.playlists.Playlists)}
	s.mu.Unlock()
	if p.Playlists == nil {
		p.Playlists = []Playlist{}
	}
	writeJSON(w, p)
}

// savePlaylists applies change and saves. advance says whether the matrix
// should move on at once (the selection changed).
func (s *Server) savePlaylists(w http.ResponseWriter, change func(*Playlists) (int, string)) bool {
	if s.store == nil {
		http.Error(w, "Playlists require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return false
	}
	if status, msg := s.changePlaylists(change); status != 0 {
		http.Error(w, msg, status)
		return false
	}
	return true
}

// changePlaylists applies change and saves, for the dashboard and for a
// device's button. It returns an HTTP status and message if it couldn't.
func (s *Server) changePlaylists(change func(*Playlists) (int, string)) (int, string) {
	if s.store == nil {
		return http.StatusServiceUnavailable, "Playlists require a writable data folder (DATA_DIR)."
	}
	s.mu.Lock()
	next := Playlists{Active: s.playlists.Active, ShuffleAll: s.playlists.ShuffleAll, Playlists: slices.Clone(s.playlists.Playlists)}
	before := s.playlistAppsLocked()
	if status, msg := change(&next); status != 0 {
		s.mu.Unlock()
		return status, msg
	}
	if err := s.store.SavePlaylists(next); err != nil {
		s.mu.Unlock()
		slog.Error("saving playlists", "err", err)
		return http.StatusInternalServerError, "Couldn't save playlists."
	}
	s.playlists = next
	changed := !slices.Equal(before, s.playlistAppsLocked())
	s.mu.Unlock()
	if changed {
		s.requestAdvance() // show something from the new selection now
	}
	return 0, ""
}

// playlistAppsLocked is the active playlist's apps, or nil for all apps.
func (s *Server) playlistAppsLocked() []string {
	if p := s.activePlaylistLocked(); p != nil {
		return p.Apps
	}
	return nil
}

func readPlaylist(w http.ResponseWriter, r *http.Request) (Playlist, bool) {
	var p Playlist
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, "Invalid JSON body.", http.StatusBadRequest)
		return p, false
	}
	if err := p.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return p, false
	}
	return p, true
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := readPlaylist(w, r)
	if !ok {
		return
	}
	p.ID = newRoutineID()
	if s.savePlaylists(w, func(ps *Playlists) (int, string) {
		if len(ps.Playlists) >= maxPlaylists {
			return http.StatusConflict, "You can have up to 50 playlists."
		}
		ps.Playlists = append(ps.Playlists, p)
		return 0, ""
	}) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, p)
	}
}

func (s *Server) handleUpdatePlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := readPlaylist(w, r)
	if !ok {
		return
	}
	p.ID = r.PathValue("id")
	if s.savePlaylists(w, func(ps *Playlists) (int, string) {
		i := slices.IndexFunc(ps.Playlists, func(x Playlist) bool { return x.ID == p.ID })
		if i < 0 {
			return http.StatusNotFound, "Playlist not found."
		}
		ps.Playlists[i] = p
		return 0, ""
	}) {
		writeJSON(w, p)
	}
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.savePlaylists(w, func(ps *Playlists) (int, string) {
		i := slices.IndexFunc(ps.Playlists, func(x Playlist) bool { return x.ID == id })
		if i < 0 {
			return http.StatusNotFound, "Playlist not found."
		}
		for _, r := range s.routines {
			if r.Playlist == id {
				return http.StatusConflict, "This playlist is used by the schedule \"" + r.Name + "\". Remove or change that schedule first."
			}
		}
		ps.Playlists = slices.Delete(ps.Playlists, i, i+1)
		if ps.Active == id {
			ps.Active = ""
		}
		return 0, ""
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleActivePlaylist chooses a playlist: {"id": "..."}, or "" for all apps.
func (s *Server) handleActivePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Expected {\"id\": ...}.", http.StatusBadRequest)
		return
	}
	if s.savePlaylists(w, func(ps *Playlists) (int, string) {
		if body.ID != "" && !slices.ContainsFunc(ps.Playlists, func(x Playlist) bool { return x.ID == body.ID }) {
			return http.StatusNotFound, "Playlist not found."
		}
		ps.Active = body.ID
		return 0, ""
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleAllApps sets the options of "all apps": {"shuffle": true or false}.
func (s *Server) handleAllApps(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Shuffle *bool `json:"shuffle"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Shuffle == nil {
		http.Error(w, `Expected {"shuffle": true or false}.`, http.StatusBadRequest)
		return
	}
	if s.savePlaylists(w, func(ps *Playlists) (int, string) {
		ps.ShuffleAll = *body.Shuffle
		return 0, ""
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
