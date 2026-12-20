package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
	"unicode/utf8"
)

// Devices are matrices paired with this server. Each has its own token
// (shown once when it's added, then stored only as a hash), which the
// firmware sends on every request to the /api/device endpoints:
//
//   GET /api/device/events?v=N  the control channel. Returns the device's
//                               state at once if its version isn't N,
//                               otherwise waits (up to eventWait) for a
//                               change. Brightness, display settings and
//                               "fetch the next image now" all come this way.
//   GET /api/device/next        the next image, when the device is ready
//                               for it.
//
// buttons.go adds the endpoints for the device's buttons and the guest WiFi
// code.
//
// Device endpoints only accept TLS connections, so tokens never cross the
// network in the clear, unless DEVICE_ALLOW_HTTP is set (e.g. behind a
// reverse proxy that terminates TLS).

const (
	devicesFn   = "devices.json"
	maxDevices  = 20
	tokenPrefix = "bbd_"

	// eventWait is how long an events request is held open with nothing new.
	// Kept under common proxy and NAT idle timeouts.
	eventWait = 25 * time.Second
	// eventRecheck is how often a held request re-evaluates the schedule, so
	// brightness changes at quiet-hours and routine boundaries promptly.
	eventRecheck = 5 * time.Second
	// onlineWindow: a device counts as online if it was heard from this
	// recently (or has an events request open).
	onlineWindow = eventWait + 15*time.Second
)

// Device is a paired matrix as stored in the data folder.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"tokenHash"` // hex SHA-256 of the token
	CreatedAt time.Time `json:"createdAt"`
	Buttons   Buttons   `json:"buttons"` // what its assignable button does (buttons.go)
	// Orientation is which way up it draws: "auto" (it follows its
	// accelerometer), "normal" or "flipped". Empty means "normal".
	Orientation string `json:"orientation,omitempty"`
}

// deviceStatus is what the server has seen of a device since it started.
type deviceStatus struct {
	LastSeen time.Time
	Address  string
	Firmware string
	MAC      string
	Version  int64 // event version the device last reported having
	Waiting  int   // open events requests
	// What the device last said about itself (buttons.go).
	ScreenOff bool   // its panel was turned off from its button
	WifiCode  string // the id of the guest WiFi code it holds, "none", or "" if it hasn't said
	Flipped   bool   // it is drawing upside down
}

// DeviceState is what the control channel delivers.
type DeviceState struct {
	Version    int64   `json:"version"`
	Brightness int     `json:"brightness"`
	Display    Display `json:"display"`
	// Advance changes when the device should fetch the next image straight
	// away, without waiting for the current one to finish (skip, show now).
	Advance int64 `json:"advance"`
	// Rev changes when something for one device did (its buttons, a wake, a
	// WiFi code), so the version moves and every device asks again.
	Rev int64 `json:"-"`
}

type deviceView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"createdAt"`
	Online    bool       `json:"online"`
	LastSeen  *time.Time `json:"lastSeen"`
	Address   string     `json:"address,omitempty"`
	Firmware  string     `json:"firmware,omitempty"`
	MAC       string     `json:"mac,omitempty"`
	InSync    bool       `json:"inSync"` // has the latest settings
	Buttons   Buttons    `json:"buttons"`
	ScreenOff bool       `json:"screenOff"` // turned off from its button
	WifiCode  bool       `json:"wifiCode"`  // it holds a guest WiFi code
	// Orientation is the setting; Flipped is which way up it is drawing now.
	Orientation string `json:"orientation"`
	Flipped     bool   `json:"flipped"`
	// Update is there when the stored firmware isn't what the device runs.
	Update *deviceUpdate `json:"update,omitempty"`
	// Showing is what it has on its panel, as far as the server knows.
	Showing *deviceShowing `json:"showing,omitempty"`
}

type deviceShowing struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newDeviceToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return tokenPrefix + hex.EncodeToString(b), nil
}

// --- persistence

func (s *Store) Devices() ([]Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ds []Device
	return ds, s.readJSON(devicesFn, &ds)
}

func (s *Store) SaveDevices(ds []Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(devicesFn, ds)
}

// --- state and the control channel

// computeStateLocked is the device state the schedule and settings call for
// now, without a version. Caller holds s.mu.
func (s *Server) computeStateLocked() DeviceState {
	p := s.planLocked()
	return DeviceState{Brightness: p.Brightness, Display: s.settings.Display, Advance: s.advance, Rev: s.deviceRev}
}

// publish recomputes the device state and, if it changed, bumps its version
// and wakes every waiting events request. Call it after anything that can
// change brightness or display settings, without holding s.mu.
func (s *Server) publish() DeviceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.computeStateLocked()
	next.Version = s.state.Version
	if next != s.state {
		next.Version++
		s.state = next
		close(s.stateChanged)
		s.stateChanged = make(chan struct{})
	}
	return s.state
}

// requestAdvance tells devices to fetch the next image now.
func (s *Server) requestAdvance() {
	s.mu.Lock()
	s.advance++
	s.mu.Unlock()
	s.publish()
}

// --- device authentication

// deviceFromRequest finds the device whose token the request carries.
func (s *Server) deviceFromRequest(r *http.Request) (Device, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, tokenPrefix) {
		return Device{}, false
	}
	h := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	var found Device
	match := false
	for _, d := range s.devices {
		// Check every device, so timing doesn't reveal how far the search got.
		if subtle.ConstantTimeCompare([]byte(h), []byte(d.TokenHash)) == 1 {
			found, match = d, true
		}
	}
	return found, match
}

// requireDevice wraps a device endpoint: TLS (unless allowed otherwise), a
// valid device token, and a note of what the device told us about itself.
func (s *Server) requireDevice(next func(http.ResponseWriter, *http.Request, Device)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil && !s.deviceAllowHTTP {
			http.Error(w, "Device endpoints require HTTPS.", http.StatusForbidden)
			return
		}
		d, ok := s.deviceFromRequest(r)
		if !ok {
			time.Sleep(failureDelay / 4) // slow down token guessing a little
			http.Error(w, "Invalid device token.", http.StatusUnauthorized)
			return
		}
		s.noteDevice(d.ID, r)
		next(w, r, d)
	}
}

func (s *Server) noteDevice(id string, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.deviceStatus[id]
	st.LastSeen = s.now()
	st.Address = host
	if v := r.Header.Get("X-Firmware-Version"); v != "" && len(v) <= 64 {
		st.Firmware = v
	}
	if v := r.Header.Get("X-Device-MAC"); v != "" && len(v) <= 32 {
		st.MAC = v
	}
	if v := r.Header.Get("X-Screen"); v != "" {
		st.ScreenOff = v == "off"
	}
	if v := r.Header.Get("X-Wifi-Code"); v != "" && len(v) <= 32 {
		st.WifiCode = v
	}
	if v := r.Header.Get("X-Flipped"); v != "" {
		st.Flipped = v == "1"
	}
	s.deviceStatus[id] = st
}

// --- device endpoints

func (s *Server) handleDeviceEvents(w http.ResponseWriter, r *http.Request, d Device) {
	have, err := strconv.ParseInt(r.URL.Query().Get("v"), 10, 64)
	if err != nil {
		have = -1 // no version: send the state now
	}
	s.mu.Lock()
	st := s.deviceStatus[d.ID]
	st.Version = have
	st.Waiting++
	s.deviceStatus[d.ID] = st
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		st := s.deviceStatus[d.ID]
		st.Waiting--
		st.LastSeen = s.now()
		s.deviceStatus[d.ID] = st
		s.mu.Unlock()
	}()

	deadline := time.NewTimer(eventWait)
	defer deadline.Stop()
	recheck := time.NewTicker(eventRecheck)
	defer recheck.Stop()
	for {
		state := s.publish()
		if state.Version != have {
			writeJSON(w, s.deviceEvent(d.ID, state))
			return
		}
		s.mu.Lock()
		changed := s.stateChanged
		s.mu.Unlock()
		select {
		case <-changed:
		case <-recheck.C:
		case <-deadline.C:
			writeJSON(w, s.deviceEvent(d.ID, state)) // nothing new; the device asks again
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleDeviceNext(w http.ResponseWriter, r *http.Request, d Device) {
	s.setBrightnessHeader(w)
	m, img, err := s.nextForDevice(r, d.ID, r.Header.Get("X-Screen") == "off")
	switch {
	case errors.Is(err, errNoModules):
		w.WriteHeader(http.StatusNoContent)
		return
	case r.Context().Err() != nil:
		return
	case err != nil:
		slog.Error("rendering for device", "device", d.Name, "err", err)
		http.Error(w, "Couldn't render the next app.", http.StatusInternalServerError)
		return
	}
	writeImage(w, m, img)
}

// nextForDevice is the frame the dashboard queued (skip or show) if there
// is one, otherwise the next app in the rotation.
//
// A reaction sent to this device comes before either, and when it ends the
// device is handed back what it was playing (reactions.go).
//
// screenOff says the device's panel is turned off. With "idle when dark" set
// and nothing to be seen, firmware that still asks is handed the current
// frame again, and no app is run.
func (s *Server) nextForDevice(r *http.Request, device string, screenOff bool) (Module, []byte, error) {
	s.mu.Lock()
	if f := s.reactionForLocked(device); f != nil {
		s.mu.Unlock()
		return f.Module, f.Image, nil
	}
	queued := s.takeQueuedLocked(device)
	if cur := s.current; queued == nil && cur != nil && s.darkLocked(screenOff) {
		s.mu.Unlock()
		return cur.Module, cur.Image, nil
	}
	s.mu.Unlock()
	m, img := Module{}, []byte(nil)
	var err error
	if queued != nil {
		m, img = queued.Module, queued.Image
	} else if m, img, err = s.RenderNext(r.Context()); err != nil {
		return m, img, err
	}
	s.mu.Lock()
	s.lastServed[device] = &Frame{Module: m, Image: img, At: s.now()}
	s.mu.Unlock()
	return m, img, nil
}

// --- admin endpoints

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := make([]deviceView, 0, len(s.devices))
	for _, d := range s.devices {
		v := deviceView{ID: d.ID, Name: d.Name, CreatedAt: d.CreatedAt, Buttons: d.Buttons, Orientation: orientationOf(d)}
		v.Buttons.Short.normalise()
		v.Buttons.Long.normalise()
		if st, ok := s.deviceStatus[d.ID]; ok {
			seen := st.LastSeen
			v.LastSeen = &seen
			v.Online = st.Waiting > 0 || now.Sub(seen) < onlineWindow
			v.Address, v.Firmware, v.MAC = st.Address, st.Firmware, st.MAC
			v.InSync = st.Version == s.state.Version
			v.ScreenOff = st.ScreenOff
			v.Flipped = st.Flipped
			v.WifiCode = st.WifiCode != "" && st.WifiCode != "none"
			v.Update = s.deviceUpdateLocked(d.ID)
		}
		if f := s.showingLocked(d.ID); f != nil {
			v.Showing = &deviceShowing{ID: f.Module.ID, Name: f.Module.Name, At: f.At}
		}
		out = append(out, v)
	}
	writeJSON(w, out)
}

// handleAddDevice pairs a new device. The token is in the response only;
// the server keeps just its hash.
func (s *Server) handleAddDevice(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Pairing devices requires a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `Expected JSON: {"name": "..."}`, http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > 40 {
		http.Error(w, "Enter a device name (up to 40 characters).", http.StatusBadRequest)
		return
	}
	token, err := newDeviceToken()
	if err != nil {
		http.Error(w, "Couldn't generate a device token.", http.StatusInternalServerError)
		return
	}
	d := Device{ID: newRoutineID(), Name: name, TokenHash: hashToken(token), CreatedAt: s.now()}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.devices) >= maxDevices {
		http.Error(w, "You can pair up to 20 devices.", http.StatusConflict)
		return
	}
	next := append(slices.Clone(s.devices), d)
	if err := s.store.SaveDevices(next); err != nil {
		slog.Error("saving devices", "err", err)
		http.Error(w, "Couldn't save the device.", http.StatusInternalServerError)
		return
	}
	s.devices = next
	slog.Info("device added", "device", name)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, map[string]any{"id": d.ID, "name": d.Name, "token": token})
}

func (s *Server) handleRemoveDevice(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Pairing devices requires a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	}
	next := slices.Delete(slices.Clone(s.devices), i, i+1)
	if err := s.store.SaveDevices(next); err != nil {
		slog.Error("saving devices", "err", err)
		http.Error(w, "Couldn't remove the device.", http.StatusInternalServerError)
		return
	}
	s.devices = next
	delete(s.deviceStatus, id)
	delete(s.pendingWifi, id)
	delete(s.reacting, id)
	delete(s.lastServed, id)
	delete(s.deviceQueued, id)
	delete(s.deviceAdvance, id)
	delete(s.wake, id)
	delete(s.lastPress, id)
	delete(s.install, id)
	s.dropButtonStateLocked()
	delete(s.snoozed, id)
	w.WriteHeader(http.StatusNoContent)
}

// handleDeviceTLS gives the dashboard what pairing needs: the certificate
// fingerprint to compare and the port the device should use.
func (s *Server) handleDeviceTLS(w http.ResponseWriter, r *http.Request) {
	if s.tls == nil {
		http.Error(w, "HTTPS is disabled. Pairing requires a writable data folder (DATA_DIR) and TLS_PORT enabled.", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, s.tls)
}
