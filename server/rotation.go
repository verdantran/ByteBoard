package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
)

// An app can be taken out of the rotation without removing it: it stays
// installed, keeps its settings and can still be shown on request (Show on
// matrix, a button's favourite, a reaction), but it never comes up by
// itself, in any playlist or routine. Which apps are out is kept in
// rotation.json.

const rotationFn = "rotation.json"

type rotationFile struct {
	Off []string `json:"off"`
}

func (s *Server) loadOff() map[string]bool {
	var f rotationFile
	if err := s.store.readJSON(rotationFn, &f); err != nil {
		slog.Error("reading the rotation", "err", err)
	}
	off := map[string]bool{}
	for _, id := range f.Off {
		off[id] = true
	}
	return off
}

// saveOffLocked writes the list. Caller holds s.mu.
func (s *Server) saveOffLocked() error {
	f := rotationFile{Off: make([]string, 0, len(s.off))}
	for id := range s.off {
		f.Off = append(f.Off, id)
	}
	slices.Sort(f.Off)
	return s.store.writeJSON(rotationFn, f)
}

// handlePutRotation takes an app out of the rotation or puts it back:
// PUT /api/apps/rotation?id=... with {"on": bool}.
func (s *Server) handlePutRotation(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Changing the rotation requires a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.On == nil {
		http.Error(w, `Expected {"on": true or false}.`, http.StatusBadRequest)
		return
	}
	id := r.URL.Query().Get("id")
	if _, _, _, ok := s.lookup(id); !ok {
		http.Error(w, errNotFound.Error(), http.StatusNotFound)
		return
	}
	s.mu.Lock()
	was := s.off[id]
	if *body.On {
		delete(s.off, id)
	} else {
		if s.off == nil {
			s.off = map[string]bool{}
		}
		s.off[id] = true
	}
	err := s.saveOffLocked()
	if err != nil { // keep memory and the file the same
		if was {
			s.off[id] = true
		} else {
			delete(s.off, id)
		}
	}
	showing := s.current != nil && s.current.Module.ID == id
	s.mu.Unlock()
	if err != nil {
		slog.Error("saving the rotation", "err", err)
		http.Error(w, "Couldn't save that.", http.StatusInternalServerError)
		return
	}
	// Taken out while it is on the matrix: move on now.
	if !*body.On && showing {
		s.requestAdvance()
	}
	s.publish()
	w.WriteHeader(http.StatusNoContent)
}
