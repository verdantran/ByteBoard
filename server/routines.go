package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// brightnessHeader tells the matrix how bright to be, 0-100. The firmware
// fades to it rather than jumping.
const brightnessHeader = "X-Brightness"

func (s *Server) setBrightnessHeader(w http.ResponseWriter) {
	s.mu.Lock()
	p := s.planLocked()
	s.mu.Unlock()
	w.Header().Set(brightnessHeader, strconv.Itoa(p.Brightness))
}

// darkLocked says whether rendering can rest: the "idle when dark" setting
// is on, and the matrix asking shows nothing (its panel is turned off, or
// the brightness is 0). Caller holds s.mu.
func (s *Server) darkLocked(screenOff bool) bool {
	return s.settings.Display.IdleWhenDark && (screenOff || s.planLocked().Brightness == 0)
}

type activeRoutine struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	End  string `json:"end"`
}

type upcomingRoutine struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

type scheduleView struct {
	Brightness int    `json:"brightness"`
	Source     string `json:"source"` // "default", "quiet" or a routine's name
	// Override is "button" or "night" while a button's choice has replaced
	// that brightness, until the schedule next changes.
	Override string           `json:"override,omitempty"`
	Quiet    bool             `json:"quiet"`
	Active   []activeRoutine  `json:"active"`
	Next     *upcomingRoutine `json:"next,omitempty"`
	Now      time.Time        `json:"now"`
	TimeZone string           `json:"timeZone"`
	// Display is the playback settings devices use, so the dashboard's
	// simulated matrix can transition the same way.
	Display Display `json:"display"`
	// Playlist is the chosen playlist's name; empty for all apps.
	Playlist string `json:"playlist,omitempty"`
}

// scheduleLocked describes the schedule right now. Caller holds s.mu.
func (s *Server) scheduleLocked() scheduleView {
	now := s.now()
	p := s.planLocked()
	v := scheduleView{Brightness: p.Brightness, Source: p.Source, Override: p.Override, Quiet: p.Quiet, Active: []activeRoutine{}, Now: now, TimeZone: now.Location().String(), Display: s.settings.Display}
	if p := s.activePlaylistLocked(); p != nil {
		v.Playlist = p.Name
	}
	for _, r := range p.Active {
		v.Active = append(v.Active, activeRoutine{r.ID, r.Name, r.End})
	}
	for _, r := range s.routines {
		if at, ok := r.nextStart(now); ok && (v.Next == nil || at.Before(v.Next.At)) {
			v.Next = &upcomingRoutine{r.ID, r.Name, at}
		}
	}
	return v
}

func (s *Server) handleRoutines(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	rs := slices.Clone(s.routines)
	s.mu.Unlock()
	if rs == nil {
		rs = []Routine{}
	}
	writeJSON(w, rs)
}

func (s *Server) readRoutine(w http.ResponseWriter, r *http.Request) (Routine, bool) {
	var rt Routine
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&rt); err != nil {
		http.Error(w, "Invalid JSON body.", http.StatusBadRequest)
		return rt, false
	}
	if err := rt.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return rt, false
	}
	if rt.Playlist != "" {
		s.mu.Lock()
		ok := slices.ContainsFunc(s.playlists.Playlists, func(p Playlist) bool { return p.ID == rt.Playlist })
		s.mu.Unlock()
		if !ok {
			http.Error(w, "Playlist not found.", http.StatusBadRequest)
			return rt, false
		}
	}
	return rt, true
}

// saveRoutines applies change to the routines and saves them. Changing
// what's eligible can strand the rotation's position, which
// nextEligibleLocked copes with.
func (s *Server) saveRoutines(w http.ResponseWriter, change func([]Routine) ([]Routine, int)) bool {
	if s.store == nil {
		http.Error(w, "Schedules require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return false
	}
	s.mu.Lock()
	next, status := change(slices.Clone(s.routines))
	if status != 0 {
		s.mu.Unlock()
		msg := map[int]string{http.StatusNotFound: "Schedule not found.", http.StatusConflict: "You can have up to 50 schedules."}[status]
		http.Error(w, msg, status)
		return false
	}
	if err := s.store.SaveRoutines(next); err != nil {
		s.mu.Unlock()
		slog.Error("saving routines", "err", err)
		http.Error(w, "Couldn't save schedules.", http.StatusInternalServerError)
		return false
	}
	s.routines = next
	s.mu.Unlock()
	s.publish() // brightness may change
	return true
}

func (s *Server) handleCreateRoutine(w http.ResponseWriter, r *http.Request) {
	rt, ok := s.readRoutine(w, r)
	if !ok {
		return
	}
	rt.ID = newRoutineID()
	if s.saveRoutines(w, func(rs []Routine) ([]Routine, int) {
		if len(rs) >= maxRoutines {
			return nil, http.StatusConflict
		}
		return append(rs, rt), 0
	}) {
		slog.Info("routine created", "routine", rt.Name)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, rt)
	}
}

func (s *Server) handleUpdateRoutine(w http.ResponseWriter, r *http.Request) {
	rt, ok := s.readRoutine(w, r)
	if !ok {
		return
	}
	rt.ID = r.PathValue("id")
	if s.saveRoutines(w, func(rs []Routine) ([]Routine, int) {
		i := slices.IndexFunc(rs, func(x Routine) bool { return x.ID == rt.ID })
		if i < 0 {
			return nil, http.StatusNotFound
		}
		rs[i] = rt
		return rs, 0
	}) {
		writeJSON(w, rt)
	}
}

func (s *Server) handleDeleteRoutine(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.saveRoutines(w, func(rs []Routine) ([]Routine, int) {
		i := slices.IndexFunc(rs, func(x Routine) bool { return x.ID == id })
		if i < 0 {
			return nil, http.StatusNotFound
		}
		return slices.Delete(rs, i, i+1), 0
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st := s.settings
	s.mu.Unlock()
	writeJSON(w, st)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Saving settings requires a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	// Decode over the current settings, so a client that doesn't send a
	// section (e.g. an older dashboard without "display") leaves it as is.
	s.mu.Lock()
	st := s.settings
	s.mu.Unlock()
	// Decoding fills a slice in place, and this one is shared with s.settings.
	st.QuietHours.Days = slices.Clone(st.QuietHours.Days)
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&st); err != nil {
		http.Error(w, "Invalid JSON body.", http.StatusBadRequest)
		return
	}
	if err := st.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if err := s.store.SaveSettings(st); err != nil {
		s.mu.Unlock()
		slog.Error("saving settings", "err", err)
		http.Error(w, "Couldn't save settings.", http.StatusInternalServerError)
		return
	}
	s.settings = st
	s.mu.Unlock()
	s.publish()
	writeJSON(w, st)
}
