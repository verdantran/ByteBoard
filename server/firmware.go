package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Firmware updates over the air.
//
// The server keeps one firmware image, uploaded in the dashboard. A paired
// device says which version it runs on every request; when the stored image
// is a newer version, the device's events carry an "update" and it shows a
// prompt in a corner of its panel. Nothing installs by itself: someone
// presses Install in the dashboard, the device's "install" number rises,
// and it downloads the image from /api/device/firmware, checks it against
// the SHA-256 it was told, and restarts into it. The prompt can be put off
// for a day at a time.

const (
	firmwareFn    = "firmware.json"
	firmwareBinFn = "firmware/firmware.bin"
	// The app partitions on the board are 3 MB.
	maxFirmwareBytes = 3 << 20
	minFirmwareBytes = 64 << 10
	// The firmware carries its version after this text, so the server can
	// read it out of an image (firmware/src/main.c).
	firmwareMarker = "ByteBoard-firmware-version:"
	// How long "remind me tomorrow" hides the prompt.
	firmwareSnooze = 24 * time.Hour

	espImageMagic  = 0xE9
	espChipESP32S3 = 9 // the chip the image was built for, at byte 12
)

// Firmware describes the stored image.
type Firmware struct {
	Version string    `json:"version"`
	Size    int       `json:"size"`
	SHA256  string    `json:"sha256"`
	AddedAt time.Time `json:"addedAt"`
}

// firmwareFile is what is kept in the data folder beside the image.
type firmwareFile struct {
	Firmware *Firmware `json:"firmware"`
	// Snoozed is device ID -> when its prompt comes back.
	Snoozed map[string]time.Time `json:"snoozed,omitempty"`
}

// eventUpdate is the "update" a device is sent while the stored firmware is
// not the version it runs.
type eventUpdate struct {
	Version string `json:"version"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
	// Prompt: show the update prompt on the panel.
	Prompt bool `json:"prompt"`
	// Install rises when the device should install this version now. The
	// first value a device sees after starting is only a baseline.
	Install int64 `json:"install"`
}

// deviceUpdate is what the dashboard is told about a device and the stored
// firmware, when they differ.
type deviceUpdate struct {
	Version string `json:"version"`
	// Newer: the stored firmware is known to be newer than the device's.
	// False when either version isn't a numbered release.
	Newer        bool       `json:"newer"`
	SnoozedUntil *time.Time `json:"snoozedUntil,omitempty"`
}

// parseVersion reads "1.2.3", with anything after a "-" or "+" ignored
// ("1.2.3-4-gabc123-dirty" is a build after 1.2.3).
func parseVersion(v string) (n [3]int, ok bool) {
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || len(p) > 6 {
			return n, false
		}
		n[i] = x
	}
	return n, true
}

// versionNewer reports whether latest is a later release than have. Builds
// that aren't numbered releases are never older or newer than anything.
func versionNewer(latest, have string) bool {
	l, ok1 := parseVersion(latest)
	h, ok2 := parseVersion(have)
	return ok1 && ok2 && slices.Compare(l[:], h[:]) > 0
}

// inspectFirmware checks that img is a ByteBoard firmware image for the
// board and reads its version.
func inspectFirmware(img []byte) (string, error) {
	switch {
	case len(img) > maxFirmwareBytes:
		return "", errors.New("That file is too large to be firmware (3 MB at most).")
	case len(img) < minFirmwareBytes || img[0] != espImageMagic:
		return "", errors.New("That isn't a firmware image. Upload the firmware.bin from a build.")
	case img[12] != espChipESP32S3 || img[13] != 0:
		return "", errors.New("That image is for a different chip. ByteBoard runs on the ESP32-S3.")
	}
	i := bytes.Index(img, []byte(firmwareMarker))
	if i < 0 {
		return "", errors.New("That image isn't ByteBoard firmware, or is from before updates over the air.")
	}
	rest := img[i+len(firmwareMarker):]
	end := bytes.IndexByte(rest, 0)
	if end <= 0 || end > 40 {
		return "", errors.New("Couldn't read the version from that image.")
	}
	version := string(rest[:end])
	for _, c := range version {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(".-_+", c)) {
			return "", errors.New("Couldn't read the version from that image.")
		}
	}
	return version, nil
}

func (s *Store) FirmwareFile() (firmwareFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var f firmwareFile
	return f, s.readJSON(firmwareFn, &f)
}

func (s *Store) SaveFirmwareFile(f firmwareFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(firmwareFn, f)
}

// loadFirmware reads the stored image and its details at start-up.
func (s *Server) loadFirmware() {
	f, err := s.store.FirmwareFile()
	if err != nil {
		slog.Error("reading firmware details", "err", err)
		return
	}
	s.snoozed = f.Snoozed
	if s.snoozed == nil {
		s.snoozed = map[string]time.Time{}
	}
	if f.Firmware == nil {
		return
	}
	img, err := s.store.ReadFile(firmwareBinFn)
	if err != nil {
		slog.Error("reading the stored firmware", "err", err)
		return
	}
	sum := sha256.Sum256(img)
	if hex.EncodeToString(sum[:]) != f.Firmware.SHA256 {
		slog.Error("the stored firmware doesn't match its details; ignoring it")
		return
	}
	s.firmware, s.firmwareImage = f.Firmware, img
}

// saveFirmwareLocked writes the details file. Caller holds s.mu.
func (s *Server) saveFirmwareLocked() error {
	return s.store.SaveFirmwareFile(firmwareFile{Firmware: s.firmware, Snoozed: s.snoozed})
}

// eventUpdateLocked is the update to tell a device about, or nil. Caller
// holds s.mu.
func (s *Server) eventUpdateLocked(id string) *eventUpdate {
	fw := s.firmware
	have := s.deviceStatus[id].Firmware
	if fw == nil || have == "" || have == fw.Version {
		return nil
	}
	return &eventUpdate{
		Version: fw.Version,
		Size:    fw.Size,
		SHA256:  fw.SHA256,
		Prompt:  versionNewer(fw.Version, have) && !s.now().Before(s.snoozed[id]),
		Install: s.install[id],
	}
}

// deviceUpdateLocked is the same for the dashboard. Caller holds s.mu.
func (s *Server) deviceUpdateLocked(id string) *deviceUpdate {
	fw := s.firmware
	have := s.deviceStatus[id].Firmware
	if fw == nil || have == "" || have == fw.Version {
		return nil
	}
	u := &deviceUpdate{Version: fw.Version, Newer: versionNewer(fw.Version, have)}
	if until, ok := s.snoozed[id]; ok && s.now().Before(until) {
		u.SnoozedUntil = &until
	}
	return u
}

// --- admin endpoints

func (s *Server) handleGetFirmware(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	fw := s.firmware
	s.mu.Unlock()
	writeJSON(w, map[string]any{"firmware": fw})
}

// handlePutFirmware stores an uploaded image (the request body) as the
// firmware to offer.
func (s *Server) handlePutFirmware(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Firmware updates require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	img, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFirmwareBytes+1))
	if err != nil {
		http.Error(w, "That file is too large to be firmware (3 MB at most).", http.StatusRequestEntityTooLarge)
		return
	}
	version, err := inspectFirmware(img)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sum := sha256.Sum256(img)
	fw := &Firmware{Version: version, Size: len(img), SHA256: hex.EncodeToString(sum[:]), AddedAt: s.now()}

	s.mu.Lock()
	if err := s.store.WriteFile(firmwareBinFn, img); err != nil {
		s.mu.Unlock()
		slog.Error("saving firmware", "err", err)
		http.Error(w, "Couldn't save the firmware.", http.StatusInternalServerError)
		return
	}
	old := s.firmware
	s.firmware = fw
	if old == nil || old.Version != fw.Version {
		s.snoozed = map[string]time.Time{} // a new version is worth saying again
	}
	if err := s.saveFirmwareLocked(); err != nil {
		s.firmware = old
		s.mu.Unlock()
		slog.Error("saving firmware details", "err", err)
		http.Error(w, "Couldn't save the firmware.", http.StatusInternalServerError)
		return
	}
	s.firmwareImage = img
	s.mu.Unlock()
	slog.Info("firmware stored", "version", version, "bytes", len(img))
	s.bumpDevices()
	writeJSON(w, map[string]any{"firmware": fw})
}

func (s *Server) handleDeleteFirmware(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Firmware updates require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	s.mu.Lock()
	old := s.firmware
	s.firmware = nil
	s.snoozed = map[string]time.Time{}
	if err := s.saveFirmwareLocked(); err != nil {
		s.firmware = old
		s.mu.Unlock()
		slog.Error("saving firmware details", "err", err)
		http.Error(w, "Couldn't remove the firmware.", http.StatusInternalServerError)
		return
	}
	s.firmwareImage = nil
	s.mu.Unlock()
	if err := s.store.RemoveAll(firmwareBinFn); err != nil {
		slog.Warn("removing the firmware image", "err", err)
	}
	s.bumpDevices()
	w.WriteHeader(http.StatusNoContent)
}

// handleDeviceUpdate acts on one device's update: install it now, hide the
// prompt for a day, or bring the prompt back.
func (s *Server) handleDeviceUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !slices.Contains([]string{"install", "snooze", "remind"}, body.Action) {
		http.Error(w, `Expected {"action": "install", "snooze" or "remind"}.`, http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	if !slices.ContainsFunc(s.devices, func(d Device) bool { return d.ID == id }) {
		s.mu.Unlock()
		http.Error(w, "Device not found.", http.StatusNotFound)
		return
	}
	if s.deviceUpdateLocked(id) == nil {
		s.mu.Unlock()
		http.Error(w, "There is no update for this device.", http.StatusConflict)
		return
	}
	switch body.Action {
	case "install":
		st := s.deviceStatus[id]
		if st.Waiting == 0 && s.now().Sub(st.LastSeen) >= onlineWindow {
			s.mu.Unlock()
			http.Error(w, "The device is offline. Try again when it is back.", http.StatusConflict)
			return
		}
		// The time, so the number still rises after the server restarts.
		s.install[id] = max(s.install[id]+1, s.now().UnixMilli())
		slog.Info("firmware install requested", "device", id, "version", s.firmware.Version)
	case "snooze", "remind":
		if s.store == nil {
			s.mu.Unlock()
			http.Error(w, "Firmware updates require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
			return
		}
		old, had := s.snoozed[id]
		if body.Action == "snooze" {
			s.snoozed[id] = s.now().Add(firmwareSnooze)
		} else {
			delete(s.snoozed, id)
		}
		if err := s.saveFirmwareLocked(); err != nil {
			if had {
				s.snoozed[id] = old
			} else {
				delete(s.snoozed, id)
			}
			s.mu.Unlock()
			slog.Error("saving firmware details", "err", err)
			http.Error(w, "Couldn't save that.", http.StatusInternalServerError)
			return
		}
	}
	s.mu.Unlock()
	s.bumpDevices()
	w.WriteHeader(http.StatusNoContent)
}

// --- device endpoint

// handleDeviceFirmware sends the stored image to a paired device.
func (s *Server) handleDeviceFirmware(w http.ResponseWriter, r *http.Request, d Device) {
	s.mu.Lock()
	fw, img := s.firmware, s.firmwareImage
	s.mu.Unlock()
	if fw == nil {
		http.Error(w, "No firmware is stored.", http.StatusNotFound)
		return
	}
	slog.Info("sending firmware", "device", d.Name, "version", fw.Version)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(img)))
	w.Header().Set("X-Firmware-Version", fw.Version)
	w.Header().Set("X-Firmware-Sha256", fw.SHA256)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}
