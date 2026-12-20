package main

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

// Which board something is for.
//
// Skip, "show now" and messages take a device: one paired board's ID, or
// nothing (or "all") for every board, as before there was a choice. A frame
// for one board waits in deviceQueued and reaches it as a change in its own
// "advance"; a frame for all is handed to every paired board, so each shows
// it, and kept in s.queued for a board paired after.
//
// The rotation itself is one for all boards: a board asking for its next app
// moves it on for the others too.

const (
	// A queued frame nobody fetched goes stale: a board that comes back
	// tomorrow must not open with yesterday's message.
	queuedFor     = 2 * time.Minute
	identifyFor   = 6 * time.Second
	identifyColor = "#8FE3C8"
)

var errUnknownBoard = errors.New("That board isn't paired any more. Choose another.")

// boardLocked resolves a request's device to a paired board's ID, or "" for
// every board. Caller holds s.mu.
func (s *Server) boardLocked(device string) (string, error) {
	if device == "" || device == "all" {
		return "", nil
	}
	if !slices.ContainsFunc(s.devices, func(d Device) bool { return d.ID == device }) {
		return "", errUnknownBoard
	}
	return device, nil
}

// board is boardLocked for a handler: it answers the request itself when the
// board isn't known.
func (s *Server) board(w http.ResponseWriter, device string) (string, bool) {
	s.mu.Lock()
	id, err := s.boardLocked(device)
	s.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return "", false
	}
	return id, true
}

// queueLocked makes f the next thing one board fetches, or every board when
// device is "". Caller holds s.mu, and then calls fetchNow.
func (s *Server) queueLocked(f *Frame, device string) {
	if device != "" {
		s.deviceQueued[device] = f
		return
	}
	s.queued = f
	for _, d := range s.devices {
		s.deviceQueued[d.ID] = f
	}
}

// takeQueuedLocked is the frame waiting for a board, if it is still fresh.
// Caller holds s.mu.
func (s *Server) takeQueuedLocked(device string) *Frame {
	f := s.deviceQueued[device]
	delete(s.deviceQueued, device)
	if f == nil {
		f = s.queued
	}
	if f == s.queued {
		s.queued = nil // it has reached a board; one paired later doesn't need it
	}
	if f != nil && s.now().Sub(f.At) > queuedFor {
		return nil
	}
	return f
}

// fetchNow tells one board, or every board when device is "", to fetch its
// next image now.
func (s *Server) fetchNow(device string) {
	if device == "" {
		s.requestAdvance()
		return
	}
	s.mu.Lock()
	s.deviceAdvance[device]++
	s.mu.Unlock()
	s.bumpDevices()
}

// showingLocked is what a board has on its panel, as far as the server
// knows: a reaction while it lasts, else the last frame it fetched. Caller
// holds s.mu.
func (s *Server) showingLocked(device string) *Frame {
	if a := s.reacting[device]; a != nil && s.now().Before(a.until) {
		return a.frame
	}
	return s.lastServed[device]
}

// handleIdentify shows a board's name on its own panel for a few seconds, so
// someone can tell which board is which.
func (s *Server) handleIdentify(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	var name string
	if i >= 0 {
		name = s.devices[i].Name
	}
	connected := s.deviceStatus[id].Waiting > 0
	s.mu.Unlock()
	switch {
	case i < 0:
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	case !connected:
		http.Error(w, "That matrix isn't connected right now.", http.StatusConflict)
		return
	}
	mod, err := s.messageModule(messageRequest{Text: name, Color: identifyColor})
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	s.renderMu.Lock()
	img, took, err := s.render(r.Context(), mod)
	s.renderMu.Unlock()
	if err != nil {
		if r.Context().Err() == nil {
			slog.Error("rendering a board's name", "err", err)
			http.Error(w, "Couldn't show the name.", http.StatusInternalServerError)
		}
		return
	}
	s.showReaction(id, &Frame{Module: mod, Image: img, At: s.now(), Took: took}, identifyFor)
	w.WriteHeader(http.StatusNoContent)
}
