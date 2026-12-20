package main

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Reactions are things to flash up on one matrix from a phone: a tap on the
// dashboard's /react page interrupts whatever that matrix is playing, shows
// the reaction for a few seconds, then puts back what was there.
//
// A reaction is either one of the built-in animations (builtin/reactions,
// drawn by tools/gen_reactions.py and embedded here already rendered, so
// they appear at once) or any installed app. Which ones are on the page, in
// what order and for how long each shows is the user's to arrange; that
// list is kept in reactions.json.
//
// Only paired devices can be sent a reaction: it reaches the device over
// the events channel, as a change in its "advance" counter.

//go:embed builtin/reactions/*.webp
var reactionFS embed.FS

// presets are the built-in animations, in the order the page offers them.
var presets = []reactionPreset{
	{ID: "thumbs-up", Name: "Thumbs up"},
	{ID: "clap", Name: "Clap"},
	{ID: "heart", Name: "Heart"},
	{ID: "laugh", Name: "Laugh"},
	{ID: "party", Name: "Party"},
	{ID: "fire", Name: "Fire"},
}

type reactionPreset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// V changes when the drawing does. The page puts it in the image's
	// address, so a redrawn reaction is never shown from an old copy.
	V string `json:"v"`
}

func init() {
	for i, p := range presets {
		if img, ok := presetImage(p.ID); ok {
			presets[i].V = presetTag(img)
		}
	}
}

func presetTag(img []byte) string {
	sum := sha256.Sum256(img)
	return hex.EncodeToString(sum[:8])
}

const (
	reactionsFn            = "reactions.json"
	defaultReactionSeconds = 4
	maxReactionSeconds     = 30
	maxReactionTiles       = 48
	maxReactionLabel       = 24
)

// ReactionTile is one button on the reactions page.
type ReactionTile struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`             // "preset" or "app"
	Preset  string `json:"preset,omitempty"` // a preset's ID
	App     string `json:"app,omitempty"`    // an installed app's ID
	Label   string `json:"label,omitempty"`  // shown on the tile; empty: the preset's or app's name
	Seconds int    `json:"seconds"`          // how long it stays on the matrix
}

type reactionsFile struct {
	// Tiles is nil until the user first saves, and the defaults apply.
	Tiles []ReactionTile `json:"tiles"`
}

func presetImage(id string) ([]byte, bool) {
	if !slices.ContainsFunc(presets, func(p reactionPreset) bool { return p.ID == id }) {
		return nil, false
	}
	img, err := reactionFS.ReadFile("builtin/reactions/" + id + ".webp")
	return img, err == nil
}

func defaultReactionTiles() []ReactionTile {
	tiles := make([]ReactionTile, 0, len(presets))
	for _, p := range presets {
		tiles = append(tiles, ReactionTile{ID: "preset-" + p.ID, Kind: "preset", Preset: p.ID, Seconds: defaultReactionSeconds})
	}
	return tiles
}

func (s *Server) reactionTiles() ([]ReactionTile, error) {
	if s.store == nil {
		return defaultReactionTiles(), nil
	}
	var f reactionsFile
	if err := s.store.readJSON(reactionsFn, &f); err != nil {
		return nil, err
	}
	if f.Tiles == nil {
		return defaultReactionTiles(), nil
	}
	return f.Tiles, nil
}

func newReactionID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// --- the page's list

func (s *Server) handleReactions(w http.ResponseWriter, r *http.Request) {
	tiles, err := s.reactionTiles()
	if err != nil {
		slog.Error("reading reactions", "err", err)
		http.Error(w, "Couldn't read the reactions.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"tiles": tiles, "presets": presets})
}

func (s *Server) handlePutReactions(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Changing reactions requires a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var body reactionsFile
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `Expected {"tiles": [...]}.`, http.StatusBadRequest)
		return
	}
	if len(body.Tiles) > maxReactionTiles {
		http.Error(w, "You can have up to 48 reactions on a page.", http.StatusBadRequest)
		return
	}
	tiles := make([]ReactionTile, 0, len(body.Tiles)) // not nil: an empty page is the user's choice
	seen := map[string]bool{}
	s.mu.Lock()
	for _, t := range body.Tiles {
		t.Label = strings.TrimSpace(t.Label)
		if t.Seconds == 0 {
			t.Seconds = defaultReactionSeconds
		}
		var problem string
		switch {
		case t.Seconds < 1 || t.Seconds > maxReactionSeconds:
			problem = "A reaction shows for 1 to 30 seconds."
		case utf8.RuneCountInString(t.Label) > maxReactionLabel:
			problem = "Labels can be up to 24 characters."
		case t.Kind == "preset":
			if _, ok := presetImage(t.Preset); !ok {
				problem = "Unknown built-in reaction."
			}
			t.App = ""
		case t.Kind == "app":
			if s.indexOf(t.App) < 0 {
				problem = "One of the apps isn't installed any more. Remove its tile and try again."
			}
			t.Preset = ""
		default:
			problem = "A reaction is a built-in animation or an app."
		}
		if problem != "" {
			s.mu.Unlock()
			http.Error(w, problem, http.StatusBadRequest)
			return
		}
		if t.ID == "" || seen[t.ID] {
			t.ID = newReactionID()
		}
		seen[t.ID] = true
		tiles = append(tiles, t)
	}
	s.mu.Unlock()
	if err := s.store.writeJSON(reactionsFn, reactionsFile{Tiles: tiles}); err != nil {
		slog.Error("saving reactions", "err", err)
		http.Error(w, "Couldn't save the reactions.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"tiles": tiles, "presets": presets})
}

// handleReactionPreset serves a built-in animation, for the page's tiles.
func (s *Server) handleReactionPreset(w http.ResponseWriter, r *http.Request) {
	img, ok := presetImage(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	// The drawings change between versions of the server, so a browser may
	// keep one but must ask whether it is still current.
	etag := `"` + presetTag(img) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Write(img)
}

// --- showing one

// activeReaction is a reaction on one device's panel.
type activeReaction struct {
	frame  *Frame
	until  time.Time
	resume *Frame // what the device was playing, to put back; nil: just carry on
	gen    int64
}

func (s *Server) handleTriggerReaction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tile   string `json:"tile"`
		Device string `json:"device"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `Expected {"tile": id, "device": id}.`, http.StatusBadRequest)
		return
	}
	tiles, err := s.reactionTiles()
	if err != nil {
		http.Error(w, "Couldn't read the reactions.", http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(tiles, func(t ReactionTile) bool { return t.ID == body.Tile })
	if i < 0 {
		http.Error(w, "That reaction isn't on the page any more.", http.StatusNotFound)
		return
	}
	tile := tiles[i]

	// One board, or every board that is connected ("" or "all").
	s.mu.Lock()
	device, err := s.boardLocked(body.Device)
	var to []string
	for _, d := range s.devices {
		if (device == "" || d.ID == device) && s.deviceStatus[d.ID].Waiting > 0 {
			to = append(to, d.ID)
		}
	}
	paired := len(s.devices)
	s.mu.Unlock()
	switch {
	case paired == 0:
		http.Error(w, "Pair a matrix in Settings before sending reactions.", http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case len(to) == 0 && device != "":
		http.Error(w, "That matrix isn't connected right now.", http.StatusConflict)
		return
	case len(to) == 0:
		http.Error(w, "No matrix is connected right now.", http.StatusConflict)
		return
	}

	frame, err := s.reactionFrame(r, tile)
	if err != nil {
		if r.Context().Err() == nil {
			slog.Error("rendering reaction", "tile", tile.ID, "err", err)
			http.Error(w, "Couldn't show that reaction.", http.StatusInternalServerError)
		}
		return
	}
	for _, id := range to {
		s.showReaction(id, frame, time.Duration(tile.Seconds)*time.Second)
	}
	w.WriteHeader(http.StatusNoContent)
}

// reactionFrame is the image for a tile: a built-in animation as it is, or
// an app rendered now. Rendering an app here doesn't move the rotation on.
func (s *Server) reactionFrame(r *http.Request, t ReactionTile) (*Frame, error) {
	if t.Kind == "preset" {
		img, ok := presetImage(t.Preset)
		if !ok {
			return nil, errors.New("unknown preset " + t.Preset)
		}
		return &Frame{Module: Module{ID: "builtin/reaction/" + t.Preset, Name: "Reaction", Source: "builtin"}, Image: img, At: s.now()}, nil
	}
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	m, _, _, ok := s.lookup(t.App)
	if !ok {
		return nil, errNotFound
	}
	img, took, err := s.render(r.Context(), m)
	if err != nil {
		return nil, err
	}
	return &Frame{Module: m, Image: img, At: s.now(), Took: took}, nil
}

// showReaction puts frame on one device now and takes it off after d.
func (s *Server) showReaction(device string, frame *Frame, d time.Duration) {
	s.mu.Lock()
	s.reactionGen++
	a := &activeReaction{frame: frame, until: s.now().Add(d), resume: s.lastServed[device], gen: s.reactionGen}
	// One reaction on top of another still goes back to what was playing
	// before the first.
	if old := s.reacting[device]; old != nil {
		a.resume = old.resume
	}
	s.reacting[device] = a
	s.deviceAdvance[device]++ // the device fetches now, and is handed the reaction
	s.mu.Unlock()
	s.bumpDevices()
	time.AfterFunc(d, func() { s.endReaction(device, a.gen) })
}

// endReaction tells the device to fetch again once a reaction's time is up;
// it is then handed what it was playing before.
func (s *Server) endReaction(device string, gen int64) {
	s.mu.Lock()
	a := s.reacting[device]
	if a == nil || a.gen != gen {
		s.mu.Unlock()
		return // a newer reaction took over, or the device has already moved on
	}
	a.until = s.now() // whatever the clock says, its time is up
	s.deviceAdvance[device]++
	s.mu.Unlock()
	s.bumpDevices()
}

// reactionFor is the frame a device should show instead of the rotation: a
// reaction while it lasts, then (once) what was playing before it. It
// returns nil when the device should carry on as usual. Caller holds s.mu.
func (s *Server) reactionForLocked(device string) *Frame {
	a := s.reacting[device]
	if a == nil {
		return nil
	}
	if s.now().Before(a.until) {
		return a.frame
	}
	delete(s.reacting, device)
	return a.resume
}
