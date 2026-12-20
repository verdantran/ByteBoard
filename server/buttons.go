package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A paired matrix has two buttons the firmware reads: UP always skips to
// the next app; DOWN has a short-press and a long-press action, chosen per
// device in the dashboard.
//
// The device carries out four actions by itself, so they work with no
// network: "screen" (panel off and on), "wifi" (show the guest WiFi code),
// "status" and "timer". For every other action it reports the press:
//
//   POST /api/device/button?press=up|short|long[&did=...]
//
// and the server does what was assigned, answering with a short text for
// the device to show. "did" says the device already handled the press
// itself and is only reporting it.
//
// The guest WiFi code is never stored here. The dashboard sends it for one
// device; it is held in memory for a few seconds until that device, which
// must be connected, collects it over its own authenticated connection:
//
//   GET /api/device/wifi-code
//
// after which only the device has it. The device deletes it by itself when
// neither press is set to show it any more.

// Button actions. The firmware knows the names in localActions.
var buttonActions = []string{
	"none", "pause", "back", "favourite", "playlist", "nextPlaylist",
	"brightness", "night", "name", "screen", "wifi", "status", "timer",
}

var localActions = []string{"screen", "wifi", "status", "timer"}

// ButtonAction is what one kind of press does.
type ButtonAction struct {
	Action   string `json:"action"`
	App      string `json:"app,omitempty"`      // "favourite": the app to show
	Playlist string `json:"playlist,omitempty"` // "playlist": the playlist to start and stop
	Minutes  int    `json:"minutes,omitempty"`  // "timer": how long
}

// Buttons is a device's DOWN button.
type Buttons struct {
	Short ButtonAction `json:"short"`
	Long  ButtonAction `json:"long"`
}

const (
	defaultTimerMinutes = 5
	maxTimerMinutes     = 180
	// minPressGap: presses from one device closer together than this are
	// ignored, so a stuck or hostile device can't flood the server.
	minPressGap = 250 * time.Millisecond
	// maxWifiNameLen is what fits beside the QR code on the panel: two rows
	// of five characters.
	maxWifiNameLen = 10
	// wifiCodeWait is how long a guest WiFi code waits in memory for its
	// device to collect it and say so.
	wifiCodeWait = 15 * time.Second
)

// brightnessSteps are the levels the "brightness" action steps through.
var brightnessSteps = []int{10, 30, 60, 100}

func (a *ButtonAction) normalise() {
	if a.Action == "" {
		a.Action = "none"
	}
	if a.Action != "favourite" {
		a.App = ""
	}
	if a.Action != "playlist" {
		a.Playlist = ""
	}
	if a.Action != "timer" {
		a.Minutes = 0
	} else if a.Minutes == 0 {
		a.Minutes = defaultTimerMinutes
	}
}

// validateLocked checks an action against the apps and playlists that
// exist. Caller holds s.mu.
func (s *Server) validateActionLocked(a ButtonAction, which string) error {
	if !slices.Contains(buttonActions, a.Action) {
		return errors.New("Unknown action for the " + which + " press.")
	}
	switch a.Action {
	case "favourite":
		if s.indexOf(a.App) < 0 {
			return errors.New("Choose an app for the " + which + " press to show.")
		}
	case "playlist":
		if !slices.ContainsFunc(s.playlists.Playlists, func(p Playlist) bool { return p.ID == a.Playlist }) {
			return errors.New("Choose a playlist for the " + which + " press.")
		}
	case "timer":
		if a.Minutes < 1 || a.Minutes > maxTimerMinutes {
			return errors.New("A timer runs for 1 to " + strconv.Itoa(maxTimerMinutes) + " minutes.")
		}
	}
	return nil
}

// --- brightness set from a button

// brightnessOverride is a brightness chosen from a button. It wins over the
// schedule until the schedule next changes its mind (quiet hours or a
// routine starting or ending), like a thermostat held until the next period.
type brightnessOverride struct {
	Value  int
	Kind   string // "button" or "night"
	Source string // the schedule's source when it was set
}

// planLocked is the schedule's plan with any button override applied.
// Caller holds s.mu.
func (s *Server) planLocked() Plan {
	p := planAt(s.now(), s.routinesLocked(), s.settings)
	if o := s.override; o != nil {
		if o.Source != p.Source {
			s.override = nil // the schedule moved on
		} else {
			p.Brightness, p.Override = o.Value, o.Kind
		}
	}
	return p
}

// --- the event the control channel delivers to one device

type deviceEvent struct {
	DeviceState
	Buttons Buttons `json:"buttons"`
	// Orientation is which way up to draw: "auto", "normal" or "flipped".
	Orientation string `json:"orientation"`
	Wake        int64  `json:"wake"`               // changes when the dashboard turns the panel back on
	WifiCode    string `json:"wifiCode,omitempty"` // "pending": collect it from /api/device/wifi-code
	// Update is there while the stored firmware isn't what the device runs
	// (firmware.go).
	Update *eventUpdate `json:"update,omitempty"`
}

func (s *Server) deviceEvent(id string, state DeviceState) deviceEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev := deviceEvent{DeviceState: state, Wake: s.wake[id]}
	// A reaction for this device alone starts and ends as a change in its
	// own "advance".
	ev.Advance += s.deviceAdvance[id]
	if i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id }); i >= 0 {
		ev.Buttons = s.devices[i].Buttons
		ev.Orientation = orientationOf(s.devices[i])
	}
	ev.Buttons.Short.normalise()
	ev.Buttons.Long.normalise()
	if p := s.pendingWifi[id]; p != nil && s.now().Before(p.expires) {
		ev.WifiCode = "pending"
	}
	ev.Update = s.eventUpdateLocked(id)
	return ev
}

// bumpDevices makes every device's event channel deliver again, after a
// change that concerns one device (its buttons, a wake, a WiFi code).
func (s *Server) bumpDevices() {
	s.mu.Lock()
	s.deviceRev++
	s.mu.Unlock()
	s.publish()
}

// --- presses

// buttonReply is the card the device shows for a press: a symbol and a
// title (at most nine characters) over one or two rows of ten characters.
// The device draws the card and picks its colour from the symbol.
type buttonReply struct {
	Icon  string `json:"icon,omitempty"` // info, ok, warn, wifi, pause, play, back, list, sun, moon, timer, heart or update
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	Level *int   `json:"level,omitempty"` // 0 to 100: drawn as a meter under the text
	Ms    int    `json:"ms,omitempty"`
}

func (s *Server) handleDeviceButton(w http.ResponseWriter, r *http.Request, d Device) {
	press := r.URL.Query().Get("press")
	if press != "up" && press != "short" && press != "long" {
		http.Error(w, "press must be up, short or long.", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	now := s.now()
	tooSoon := now.Sub(s.lastPress[d.ID]) < minPressGap
	s.lastPress[d.ID] = now
	var action ButtonAction
	if i := slices.IndexFunc(s.devices, func(x Device) bool { return x.ID == d.ID }); i >= 0 {
		action = s.devices[i].Buttons.Short
		if press == "long" {
			action = s.devices[i].Buttons.Long
		}
	}
	s.mu.Unlock()
	if tooSoon {
		http.Error(w, "Too many presses.", http.StatusTooManyRequests)
		return
	}
	// The device handled it and is only saying so; requireDevice has
	// already noted its screen state from the request.
	if r.URL.Query().Get("did") != "" {
		writeJSON(w, buttonReply{})
		return
	}
	if press == "up" {
		action = ButtonAction{Action: "skip"}
	}
	action.normalise()
	slog.Info("button", "device", d.Name, "press", press, "action", action.Action)
	writeJSON(w, s.runAction(r.Context(), action))
}

// runAction carries out a button action and says what the device should show.
func (s *Server) runAction(ctx context.Context, a ButtonAction) buttonReply {
	switch a.Action {
	case "skip":
		if !s.showNext(ctx) {
			return buttonReply{Icon: "warn", Title: "NO APPS", Text: "nothing to show"}
		}
	case "pause":
		s.mu.Lock()
		s.paused = !s.paused
		s.pausedByButton = s.paused
		paused := s.paused
		s.mu.Unlock()
		if paused {
			return buttonReply{Icon: "pause", Title: "PAUSED", Text: "staying on this"}
		}
		return buttonReply{Icon: "play", Title: "PLAYING", Text: "moving on again"}
	case "back":
		s.mu.Lock()
		prev := s.previous
		s.mu.Unlock()
		if prev == "" {
			return buttonReply{Icon: "back", Title: "BACK", Text: "nothing before"}
		}
		if _, err := s.Show(ctx, prev, ""); err != nil {
			return buttonReply{Icon: "warn", Title: "BACK", Text: "can't show it"}
		}
		s.requestAdvance()
	case "favourite":
		if _, err := s.Show(ctx, a.App, ""); err != nil {
			return buttonReply{Icon: "warn", Title: "FAVOURITE", Text: "can't show it"}
		}
		s.requestAdvance()
	case "playlist", "nextPlaylist":
		name, err := s.switchPlaylist(a)
		if err != nil {
			return buttonReply{Icon: "warn", Title: "PLAYLIST", Text: "none to play"}
		}
		return buttonReply{Icon: "list", Title: "PLAYLIST", Text: name, Ms: 2500}
	case "brightness":
		s.mu.Lock()
		p := planAt(s.now(), s.routinesLocked(), s.settings)
		cur := s.planLocked().Brightness
		next := brightnessSteps[0]
		for _, v := range brightnessSteps {
			if v > cur {
				next = v
				break
			}
		}
		s.override = &brightnessOverride{Value: next, Kind: "button", Source: p.Source}
		s.mu.Unlock()
		s.publish()
		return buttonReply{Icon: "sun", Title: "BRIGHT", Text: strconv.Itoa(next) + "%", Level: &next}
	case "night":
		s.mu.Lock()
		p := planAt(s.now(), s.routinesLocked(), s.settings)
		on := s.override == nil || s.override.Kind != "night"
		if on {
			s.override = &brightnessOverride{Value: s.settings.QuietHours.Brightness, Kind: "night", Source: p.Source}
		} else {
			s.override = nil
		}
		s.mu.Unlock()
		s.publish()
		if on {
			return buttonReply{Icon: "moon", Title: "NIGHT", Text: "on"}
		}
		return buttonReply{Icon: "moon", Title: "NIGHT", Text: "off"}
	case "name":
		s.mu.Lock()
		cur := s.current
		s.mu.Unlock()
		if cur == nil {
			return buttonReply{Icon: "info", Title: "SHOWING", Text: "nothing yet"}
		}
		return buttonReply{Icon: "info", Title: "SHOWING", Text: asciiOnly(cur.Module.Name), Ms: 4000}
	}
	return buttonReply{} // none, or an action the device carries out itself
}

// showNext moves the matrix on to the next app now, as Skip does.
func (s *Server) showNext(ctx context.Context) bool {
	if _, _, err := s.renderNextNow(ctx); err != nil {
		return false
	}
	s.mu.Lock()
	s.queueLocked(s.current, "")
	s.mu.Unlock()
	s.requestAdvance()
	return true
}

// switchPlaylist starts or stops a.Playlist ("playlist"), or moves to the
// next playlist in the list and then back to all apps ("nextPlaylist").
// It returns the name of what is playing now.
func (s *Server) switchPlaylist(a ButtonAction) (string, error) {
	name := "All apps"
	status, _ := s.changePlaylists(func(ps *Playlists) (int, string) {
		if len(ps.Playlists) == 0 {
			return http.StatusNotFound, ""
		}
		i := slices.IndexFunc(ps.Playlists, func(p Playlist) bool { return p.ID == ps.Active })
		switch {
		case a.Action == "playlist" && ps.Active == a.Playlist:
			ps.Active = ""
		case a.Action == "playlist":
			j := slices.IndexFunc(ps.Playlists, func(p Playlist) bool { return p.ID == a.Playlist })
			if j < 0 {
				return http.StatusNotFound, ""
			}
			ps.Active, name = a.Playlist, ps.Playlists[j].Name
		case i+1 < len(ps.Playlists):
			ps.Active, name = ps.Playlists[i+1].ID, ps.Playlists[i+1].Name
		default:
			ps.Active = ""
		}
		return 0, ""
	})
	if status != 0 {
		return "", errors.New("no playlist")
	}
	return asciiOnly(name), nil
}

// asciiOnly keeps what the device's font can draw.
func asciiOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 32 && r <= 126:
			b.WriteRune(r)
		case r == '’' || r == '‘':
			b.WriteByte('\'')
		case r == '–' || r == '—':
			b.WriteByte('-')
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 32 || s[i] > 126 {
			return false
		}
	}
	return true
}

// --- admin: what a device's button does

func (s *Server) handlePutButtons(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Device settings require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var b Buttons
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		http.Error(w, "Expected the short and long press actions as JSON.", http.StatusBadRequest)
		return
	}
	b.Short.normalise()
	b.Long.normalise()
	id := r.PathValue("id")

	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		s.mu.Unlock()
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	}
	for which, a := range map[string]ButtonAction{"short": b.Short, "long": b.Long} {
		if err := s.validateActionLocked(a, which); err != nil {
			s.mu.Unlock()
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	next := slices.Clone(s.devices)
	next[i].Buttons = b
	if err := s.store.SaveDevices(next); err != nil {
		s.mu.Unlock()
		slog.Error("saving devices", "err", err)
		http.Error(w, "Couldn't save the button settings.", http.StatusInternalServerError)
		return
	}
	s.devices = next
	s.dropButtonStateLocked()
	s.mu.Unlock()
	s.bumpDevices()
	writeJSON(w, b)
}

// dropButtonStateLocked undoes what a button left behind once no button can
// undo it: a pause made from a button when no device has a pause button any
// more (one made in the dashboard stays), and a
// brightness or night mode chosen from a button likewise. Caller holds s.mu.
func (s *Server) dropButtonStateLocked() {
	has := func(action string) bool {
		return slices.ContainsFunc(s.devices, func(d Device) bool {
			return d.Buttons.Short.Action == action || d.Buttons.Long.Action == action
		})
	}
	if s.paused && s.pausedByButton && !has("pause") {
		s.paused = false
		slog.Info("playback resumed: no button pauses any more")
	}
	if o := s.override; o != nil && (o.Kind == "button" && !has("brightness") || o.Kind == "night" && !has("night")) {
		s.override = nil
		slog.Info("brightness back to the schedule: no button sets it any more")
	}
}

// orientations are the ways up a device can be told to draw.
var orientations = []string{"auto", "normal", "flipped"}

func orientationOf(d Device) string {
	if d.Orientation == "" {
		return "normal"
	}
	return d.Orientation
}

// handlePutOrientation sets which way up a device draws: following its
// accelerometer, or locked one way.
func (s *Server) handlePutOrientation(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Device settings require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Orientation string `json:"orientation"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !slices.Contains(orientations, body.Orientation) {
		http.Error(w, `Expected {"orientation": "auto", "normal" or "flipped"}.`, http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		s.mu.Unlock()
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	}
	next := slices.Clone(s.devices)
	next[i].Orientation = body.Orientation
	if err := s.store.SaveDevices(next); err != nil {
		s.mu.Unlock()
		slog.Error("saving devices", "err", err)
		http.Error(w, "Couldn't save the orientation.", http.StatusInternalServerError)
		return
	}
	s.devices = next
	s.mu.Unlock()
	s.bumpDevices()
	w.WriteHeader(http.StatusNoContent)
}

// handleWake turns a device's panel back on after it was turned off from
// its button.
func (s *Server) handleWake(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	known := slices.ContainsFunc(s.devices, func(d Device) bool { return d.ID == id })
	if known {
		s.wake[id]++
	}
	s.mu.Unlock()
	if !known {
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	}
	s.bumpDevices()
	w.WriteHeader(http.StatusNoContent)
}

// --- admin: playback and brightness the buttons changed

func (s *Server) handlePlayback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `Expected {"paused": true or false}.`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.paused = body.Paused
	s.pausedByButton = false
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearOverride(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.override = nil
	s.mu.Unlock()
	s.publish()
	w.WriteHeader(http.StatusNoContent)
}

// --- the guest WiFi code

// pendingWifi is a guest WiFi code (or a request to remove one) on its way
// to a device. It lives here for at most wifiCodeWait.
type pendingWifi struct {
	id       string // the device reports this back once it has stored the code
	name     string
	ssid     string
	password string
	clear    bool
	expires  time.Time
}

// secureRequest says whether the request reached us encrypted: directly
// over TLS, through a proxy that says so, or from this machine.
func secureRequest(r *http.Request) bool {
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handlePutWifiCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"` // what the panel calls the network beside the QR code
		SSID     string `json:"ssid"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Expected the network name and password as JSON.", http.StatusBadRequest)
		return
	}
	if !secureRequest(r) {
		http.Error(w, "Open the dashboard over HTTPS to send a WiFi password.", http.StatusForbidden)
		return
	}
	switch {
	case body.SSID == "" || len(body.SSID) > 32:
		http.Error(w, "Enter the network's name (up to 32 characters).", http.StatusBadRequest)
		return
	case len(body.Password) > 63:
		http.Error(w, "The password can be at most 63 characters.", http.StatusBadRequest)
		return
	case len(body.Name) > maxWifiNameLen:
		http.Error(w, "The display name can be at most "+strconv.Itoa(maxWifiNameLen)+" characters.", http.StatusBadRequest)
		return
	case !isPrintableASCII(body.Name) || !isPrintableASCII(body.SSID) || !isPrintableASCII(body.Password):
		http.Error(w, "The matrix can only show plain letters, digits and symbols (ASCII).", http.StatusBadRequest)
		return
	}
	s.relayWifiCode(w, r, &pendingWifi{name: strings.TrimSpace(body.Name), ssid: body.SSID, password: body.Password})
}

func (s *Server) handleDeleteWifiCode(w http.ResponseWriter, r *http.Request) {
	s.relayWifiCode(w, r, &pendingWifi{clear: true})
}

// relayWifiCode holds p for the device to collect and waits until the
// device reports having stored (or removed) it. Nothing is kept if it doesn't.
func (s *Server) relayWifiCode(w http.ResponseWriter, r *http.Request, p *pendingWifi) {
	id := r.PathValue("id")
	nonce := make([]byte, 8)
	rand.Read(nonce)
	p.id = hex.EncodeToString(nonce)
	want := p.id
	if p.clear {
		want = "none"
	}

	s.mu.Lock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	known := i >= 0
	connected := s.deviceStatus[id].Waiting > 0
	// The device deletes its code when neither press shows it, so one sent
	// before the action is assigned wouldn't last.
	shown := known && (s.devices[i].Buttons.Short.Action == "wifi" || s.devices[i].Buttons.Long.Action == "wifi")
	if !p.clear && known && !shown {
		s.mu.Unlock()
		http.Error(w, "Set a press to show the guest WiFi code and save first.", http.StatusConflict)
		return
	}
	if known && connected {
		p.expires = s.now().Add(wifiCodeWait)
		s.pendingWifi[id] = p
	}
	s.mu.Unlock()
	switch {
	case !known:
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	case !connected:
		http.Error(w, "The matrix isn't connected right now. Nothing was sent; try again when it's online.", http.StatusConflict)
		return
	}
	defer func() {
		s.mu.Lock()
		if s.pendingWifi[id] == p {
			delete(s.pendingWifi, id)
		}
		s.mu.Unlock()
	}()
	s.bumpDevices()

	deadline := time.NewTimer(wifiCodeWait)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		s.mu.Lock()
		done := s.deviceStatus[id].WifiCode == want
		s.mu.Unlock()
		if done {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			http.Error(w, "The matrix didn't confirm in time. Nothing was kept on the server; try again.", http.StatusGatewayTimeout)
			return
		case <-r.Context().Done():
			return
		}
	}
}

// handleDeviceWifiCode hands a waiting code to its device, once.
func (s *Server) handleDeviceWifiCode(w http.ResponseWriter, r *http.Request, d Device) {
	s.mu.Lock()
	p := s.pendingWifi[d.ID]
	delete(s.pendingWifi, d.ID)
	live := p != nil && s.now().Before(p.expires)
	s.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if !live {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if p.clear {
		writeJSON(w, map[string]any{"id": p.id, "clear": true})
	} else {
		writeJSON(w, map[string]any{"id": p.id, "name": p.name, "ssid": p.ssid, "password": p.password})
	}
	s.bumpDevices() // nothing is pending any more
}
