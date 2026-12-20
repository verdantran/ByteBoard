package main

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A message is text sent from the dashboard to show on the matrix now. It's
// rendered by a built-in app and queued like "show on matrix now", so it
// interrupts whatever is playing; the rotation then carries on.

//go:embed builtin/message.star
var messageStar []byte

const (
	messageID       = "builtin/message"
	maxMessageRunes = 200
)

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

type messageRequest struct {
	Text  string `json:"text"`
	Color string `json:"color"`
	// Device is one paired board's ID; empty or "all" sends to every board.
	Device string `json:"device"`
}

func (m *messageRequest) validate() error {
	// One line: the font has no use for tabs or newlines.
	m.Text = strings.Join(strings.FieldsFunc(m.Text, unicode.IsSpace), " ")
	if m.Text == "" {
		return errors.New("Enter a message.")
	}
	if utf8.RuneCountInString(m.Text) > maxMessageRunes {
		return errors.New("Messages can be up to 200 characters.")
	}
	if m.Color == "" {
		m.Color = "#FFFFFF"
	}
	if !hexColorRe.MatchString(m.Color) {
		return errors.New("Colour must be a hex code like #FFB020.")
	}
	return nil
}

// messageModule writes the built-in message app where pixlet can read it.
func (s *Server) messageModule(m messageRequest) (Module, error) {
	if s.store == nil {
		return Module{}, errors.New("Sending messages requires a writable data folder (DATA_DIR).")
	}
	rel := filepath.Join("builtin", "message.star")
	if err := s.store.WriteFile(rel, messageStar); err != nil {
		return Module{}, err
	}
	return Module{
		ID:           messageID,
		Name:         "Message",
		Source:       "builtin",
		StarFilePath: s.store.Abs(rel),
		args:         []string{"text=" + m.Text, "color=" + m.Color},
	}, nil
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	var m messageRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		http.Error(w, "Invalid JSON body.", http.StatusBadRequest)
		return
	}
	if err := m.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	mod, err := s.messageModule(m)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	device, ok := s.board(w, m.Device)
	if !ok {
		return
	}
	s.renderMu.Lock()
	img, took, err := s.render(r.Context(), mod)
	if err == nil {
		s.mu.Lock()
		if device == "" {
			s.setCurrent(mod, img, took)
			s.queueLocked(s.current, "")
		} else {
			// For one board: the others, and the rotation, carry on.
			s.queueLocked(&Frame{Module: mod, Image: img, At: s.now(), Took: took}, device)
		}
		s.mu.Unlock()
	}
	s.renderMu.Unlock()
	if err != nil {
		if r.Context().Err() == nil {
			slog.Error("rendering message", "err", err)
			http.Error(w, "Couldn't render the message.", http.StatusInternalServerError)
		}
		return
	}
	s.fetchNow(device) // paired devices fetch it straight away
	slog.Info("message sent", "chars", utf8.RuneCountInString(m.Text), "to", cmp.Or(device, "all"))
	w.WriteHeader(http.StatusNoContent)
}
