package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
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
// prompt in a corner of its panel. Unless automatic installs are on,
// nothing installs by itself: someone presses Install in the dashboard, the
// device's "install" number rises, and it downloads the image from
// /api/device/firmware, checks it against the SHA-256 it was told, and
// restarts into it. The prompt can be put off for a day at a time.
//
// With automatic installs on (off unless someone turns them on), the server
// asks for the install itself at a set time of day: see autoInstallDue.
//
// Images also arrive by themselves from the project's releases on GitHub
// (releases.go). Those are signed, and the signature goes to the device with
// the image: firmware built as a release refuses an image without a good one.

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
	// Automatic installs are asked for from their set time until this long
	// after, so a server or device that was away at the minute still gets one.
	autoInstallWindow  = time.Hour
	autoInstallCheck   = 30 * time.Second
	defaultAutoInstall = "03:00"

	espImageMagic  = 0xE9
	espChipESP32S3 = 9 // the chip the image was built for, at byte 12
)

// Firmware describes the stored image.
type Firmware struct {
	Version string    `json:"version"`
	Size    int       `json:"size"`
	SHA256  string    `json:"sha256"`
	AddedAt time.Time `json:"addedAt"`
	// Source is "upload" (from the dashboard) or "release" (fetched from
	// GitHub, releases.go).
	Source string `json:"source,omitempty"`
	// Signature is the release's signature over the image (base64, an
	// ECDSA P-256 signature of its SHA-256), or "" for an unsigned image.
	// Firmware built as a release installs nothing without one.
	Signature string `json:"signature,omitempty"`
}

// firmwareFile is what is kept in the data folder beside the image.
type firmwareFile struct {
	Firmware *Firmware `json:"firmware"`
	// Snoozed is device ID -> when its prompt comes back.
	Snoozed map[string]time.Time `json:"snoozed,omitempty"`
	// What is known of the releases on GitHub (releases.go).
	Releases releaseState `json:"releases"`
	// Installing updates at a set time, and which version each device has
	// already downloaded (device ID -> version).
	AutoInstall autoInstall       `json:"autoInstall"`
	Tried       map[string]string `json:"tried,omitempty"`
}

// autoInstall is the setting for installing updates without being asked.
type autoInstall struct {
	Enabled bool `json:"enabled"`
	// Time is when, as "HH:MM" in the server's time zone (TZ).
	Time string `json:"time"`
}

// eventUpdate is the "update" a device is sent while the stored firmware is
// not the version it runs.
type eventUpdate struct {
	Version string `json:"version"`
	Size    int    `json:"size"`
	SHA256  string `json:"sha256"`
	// Sig is the image's release signature (base64), if it has one.
	Sig string `json:"sig,omitempty"`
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
	// AutoAt is the time of day ("HH:MM") this update will install itself,
	// if it is going to.
	AutoAt string `json:"autoAt,omitempty"`
}

// The public half of the key releases are signed with. The firmware carries
// the same key (firmware/release_key.pub); a test keeps the two in step.
//
//go:embed builtin/firmware_release_key.pub
var releaseKeyPEM []byte

// releaseSigned reports whether sig is the release key's signature of img.
func releaseSigned(img, sig []byte) bool {
	block, _ := pem.Decode(releaseKeyPEM)
	if block == nil {
		return false
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := pub.(*ecdsa.PublicKey)
	if err != nil || !ok {
		return false
	}
	sum := sha256.Sum256(img)
	return ecdsa.VerifyASN1(key, sum[:], sig)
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
		return "", errors.New("That image isn't ByteBoard firmware, or is too old for over-the-air updates.")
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
	s.releases = f.Releases
	s.tried = f.Tried
	if _, err := minutes(f.AutoInstall.Time); err == nil {
		s.autoInstall = f.AutoInstall
	}
	if s.snoozed == nil {
		s.snoozed = map[string]time.Time{}
	}
	if s.tried == nil {
		s.tried = map[string]string{}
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
	return s.store.SaveFirmwareFile(firmwareFile{Firmware: s.firmware, Snoozed: s.snoozed, Releases: s.releases,
		AutoInstall: s.autoInstall, Tried: s.tried})
}

// autoInstallsLocked reports whether the stored firmware would install
// itself on a device running version have. Only a signed image that is a
// later release does, and only once: a device that downloaded this version
// and still isn't running it (the image failed its checks, or the device went
// back to the version it had) is left for someone to look at. Caller holds
// s.mu.
func (s *Server) autoInstallsLocked(id, have string) bool {
	fw := s.firmware
	return s.autoInstall.Enabled && fw != nil && fw.Signature != "" &&
		versionNewer(fw.Version, have) && s.tried[id] != fw.Version
}

// autoInstallDue asks for the stored firmware to be installed on every
// device it should install itself on, during the hour that starts at the set
// time. It reports how many it asked. A device that is offline then is asked
// on a later day.
func (s *Server) autoInstallDue() int {
	s.mu.Lock()
	now := s.now()
	at, err := minutes(s.autoInstall.Time)
	since := (now.Hour()*60 + now.Minute() - at + 24*60) % (24 * 60)
	if err != nil || !s.autoInstall.Enabled || s.firmware == nil || since >= int(autoInstallWindow/time.Minute) {
		s.mu.Unlock()
		return 0
	}
	asked := 0
	for _, d := range s.devices {
		st := s.deviceStatus[d.ID]
		online := st.Waiting > 0 || now.Sub(st.LastSeen) < onlineWindow
		if !online || !s.autoInstallsLocked(d.ID, st.Firmware) || s.install[d.ID].Version == s.firmware.Version {
			continue
		}
		s.install[d.ID] = installAsk{At: max(s.install[d.ID].At+1, now.UnixMilli()), Version: s.firmware.Version}
		slog.Info("firmware install requested", "device", d.ID, "version", s.firmware.Version, "by", "the automatic update")
		asked++
	}
	s.mu.Unlock()
	if asked > 0 {
		s.bumpDevices()
	}
	return asked
}

// WatchAutoInstall runs the automatic installs until ctx ends.
func (s *Server) WatchAutoInstall(ctx context.Context) {
	t := time.NewTicker(autoInstallCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.autoInstallDue()
		}
	}
}

// eventUpdateLocked is the update to tell a device about, or nil. Caller
// holds s.mu.
func (s *Server) eventUpdateLocked(id string) *eventUpdate {
	fw := s.firmware
	have := s.deviceStatus[id].Firmware
	if fw == nil || have == "" || have == fw.Version {
		return nil
	}
	// An install is asked for one version, once. The number left over from
	// an earlier one must not reach the device: fresh from that update it
	// counts from 0, and would take any number as "install this now".
	var install int64
	if ask := s.install[id]; ask.Version == fw.Version {
		install = ask.At
	}
	return &eventUpdate{
		Version: fw.Version,
		Size:    fw.Size,
		SHA256:  fw.SHA256,
		Sig:     fw.Signature,
		Prompt:  versionNewer(fw.Version, have) && !s.now().Before(s.snoozed[id]),
		Install: install,
	}
}

// installAsk is one press of Install: when (a number that only rises, even
// across restarts), and for which firmware version.
type installAsk struct {
	At      int64
	Version string
}

// deviceUpdateLocked is the same for the dashboard. Caller holds s.mu.
func (s *Server) deviceUpdateLocked(id string) *deviceUpdate {
	fw := s.firmware
	have := s.deviceStatus[id].Firmware
	if fw == nil || have == "" || have == fw.Version {
		return nil
	}
	u := &deviceUpdate{Version: fw.Version, Newer: versionNewer(fw.Version, have)}
	if s.autoInstallsLocked(id, have) {
		u.AutoAt = s.autoInstall.Time
	}
	if until, ok := s.snoozed[id]; ok && s.now().Before(until) {
		u.SnoozedUntil = &until
	}
	return u
}

// --- admin endpoints

func (s *Server) handleGetFirmware(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	fw, rel, auto := s.firmware, s.releases, s.autoInstall
	s.mu.Unlock()
	writeJSON(w, map[string]any{"firmware": fw, "releases": s.releaseView(rel), "autoInstall": auto})
}

// handlePutAutoInstall turns automatic installs on or off, or sets their time.
func (s *Server) handlePutAutoInstall(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Firmware updates require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Enabled *bool   `json:"enabled"`
		Time    *string `json:"time"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Enabled == nil && body.Time == nil {
		http.Error(w, `Expected {"enabled": true or false, "time": "HH:MM"}.`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	old := s.autoInstall
	if body.Enabled != nil {
		s.autoInstall.Enabled = *body.Enabled
	}
	if body.Time != nil {
		if _, err := minutes(*body.Time); err != nil {
			s.mu.Unlock()
			http.Error(w, "Automatic update time: "+err.Error(), http.StatusBadRequest)
			return
		}
		s.autoInstall.Time = *body.Time
	}
	if err := s.saveFirmwareLocked(); err != nil {
		s.autoInstall = old
		s.mu.Unlock()
		slog.Error("saving firmware details", "err", err)
		http.Error(w, "Couldn't save that.", http.StatusInternalServerError)
		return
	}
	s.mu.Unlock()
	s.handleGetFirmware(w, r)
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
	// A release's signature may come with it, as ?sig=<base64>.
	var sig []byte
	if q := r.URL.Query().Get("sig"); q != "" {
		if sig, err = base64.StdEncoding.DecodeString(q); err != nil {
			http.Error(w, "The signature isn't valid base64.", http.StatusBadRequest)
			return
		}
	}
	fw, err := s.storeFirmware(img, sig, "upload")
	var bad badFirmware
	switch {
	case errors.As(err, &bad):
		http.Error(w, bad.Error(), http.StatusBadRequest)
	case err != nil:
		slog.Error("saving firmware", "err", err)
		http.Error(w, "Couldn't save the firmware.", http.StatusInternalServerError)
	default:
		writeJSON(w, map[string]any{"firmware": fw})
	}
}

// badFirmware is why an image was refused, in words for the dashboard.
type badFirmware struct{ error }

// storeFirmware checks an image (and its signature, if it has one) and
// makes it the firmware on offer. source is "upload" or "release".
func (s *Server) storeFirmware(img, sig []byte, source string) (*Firmware, error) {
	version, err := inspectFirmware(img)
	if err != nil {
		return nil, badFirmware{err}
	}
	if len(sig) > 0 && !releaseSigned(img, sig) {
		return nil, badFirmware{errors.New("The signature doesn't match this image and ByteBoard's release key.")}
	}
	sum := sha256.Sum256(img)
	fw := &Firmware{Version: version, Size: len(img), SHA256: hex.EncodeToString(sum[:]), AddedAt: s.now(),
		Source: source, Signature: base64.StdEncoding.EncodeToString(sig)}

	s.mu.Lock()
	if err := s.store.WriteFile(firmwareBinFn, img); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	old := s.firmware
	s.firmware = fw
	if old == nil || old.Version != fw.Version {
		s.snoozed = map[string]time.Time{} // a new version is worth saying again
		s.tried = map[string]string{}
	}
	if err := s.saveFirmwareLocked(); err != nil {
		s.firmware = old
		s.mu.Unlock()
		return nil, err
	}
	s.firmwareImage = img
	s.mu.Unlock()
	slog.Info("firmware stored", "version", version, "bytes", len(img), "source", source, "signed", len(sig) > 0)
	s.bumpDevices()
	return fw, nil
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
	s.tried = map[string]string{}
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
			http.Error(w, "The device is offline. Try again when it's back online.", http.StatusConflict)
			return
		}
		// The time, so the number still rises after the server restarts.
		s.install[id] = installAsk{At: max(s.install[id].At+1, s.now().UnixMilli()), Version: s.firmware.Version}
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
	// Remembered, so this version is not sent to this device by itself again
	// if it doesn't take.
	if fw != nil && s.tried[d.ID] != fw.Version {
		s.tried[d.ID] = fw.Version
		if err := s.saveFirmwareLocked(); err != nil {
			slog.Warn("saving firmware details", "err", err)
		}
	}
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
