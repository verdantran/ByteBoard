package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// fakeFirmware is the least that passes for an image: the magic byte, the
// chip, and the version marker.
func fakeFirmware(version string) string {
	img := make([]byte, minFirmwareBytes)
	img[0] = espImageMagic
	img[12] = espChipESP32S3
	copy(img[1024:], firmwareMarker+version+"\x00")
	return string(img)
}

func TestVersionNewer(t *testing.T) {
	for _, c := range []struct {
		latest, have string
		want         bool
	}{
		{"1.3.0", "1.2.9", true},
		{"1.10.0", "1.9.0", true},
		{"1.3.0", "1.3.0", false},
		{"1.3.0", "1.3.0-2-gabc1234-dirty", false},
		{"1.3.0", "1.2.0-2-gabc1234", true},
		{"1.2.0", "1.3.0", false},
		{"1.3.0", "70bd3f4", false}, // not a numbered release: never prompted
		{"70bd3f4", "1.0.0", false},
		{"1.3", "1.2.0", false},
	} {
		if got := versionNewer(c.latest, c.have); got != c.want {
			t.Errorf("versionNewer(%q, %q) = %v, want %v", c.latest, c.have, got, c.want)
		}
	}
}

func TestFirmwareUploadIsChecked(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star"})
	if rec := do(h, "PUT", "/api/firmware", fakeFirmware("1.3.0"), nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous upload: %d", rec.Code)
	}
	wrongChip := []byte(fakeFirmware("1.3.0"))
	wrongChip[12] = 5
	for name, body := range map[string]string{
		"not an image": strings.Repeat("x", minFirmwareBytes),
		"too small":    "\xE9",
		"wrong chip":   string(wrongChip),
		"no version":   strings.Replace(fakeFirmware("1.3.0"), firmwareMarker, strings.Repeat("y", len(firmwareMarker)), 1),
		"odd version":  fakeFirmware("1.3 0"),
	} {
		if rec := do(h, "PUT", "/api/firmware", body, bearer); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := do(h, "PUT", "/api/firmware", fakeFirmware("1.3.0"), bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	got := decode[struct{ Firmware Firmware }](t, rec).Firmware
	if got.Version != "1.3.0" || got.Size != minFirmwareBytes || len(got.SHA256) != 64 {
		t.Fatalf("stored = %+v", got)
	}
}

type updateEvent struct {
	Update *eventUpdate `json:"update"`
}

func TestFirmwareUpdateFlow(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, h, dataDir := storeServer(t, []string{"a.star"})
	s.now = func() time.Time { return now }
	id, token := pair(t, h, "Kitchen")
	old := map[string]string{"X-Firmware-Version": "1.2.0"}
	event := func(hdr map[string]string) *eventUpdate {
		t.Helper()
		rec := deviceDo(h, "/api/device/events", token, hdr)
		if rec.Code != http.StatusOK {
			t.Fatalf("events: %d %s", rec.Code, rec.Body)
		}
		return decode[updateEvent](t, rec).Update
	}
	update := func(action string) int {
		return do(h, "POST", "/api/devices/"+id+"/update", `{"action":"`+action+`"}`, bearer).Code
	}

	// Nothing stored: nothing to say, nothing to fetch or act on.
	if u := event(old); u != nil {
		t.Fatalf("update with no firmware = %+v", u)
	}
	if rec := deviceDo(h, "/api/device/firmware", token, old); rec.Code != http.StatusNotFound {
		t.Fatalf("firmware with none stored: %d", rec.Code)
	}
	if code := update("install"); code != http.StatusConflict {
		t.Fatalf("install with no firmware: %d", code)
	}

	img := fakeFirmware("1.3.0")
	if rec := do(h, "PUT", "/api/firmware", img, bearer); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	u := event(old)
	if u == nil || u.Version != "1.3.0" || !u.Prompt || u.Size != len(img) || u.Install != 0 {
		t.Fatalf("update = %+v", u)
	}
	// Only a paired device may download it, and it gets the image whole.
	if rec := do(h, "GET", "/api/device/firmware", "", bearer); rec.Code == http.StatusOK {
		t.Fatal("the admin password fetched the firmware as a device")
	}
	rec := deviceDo(h, "/api/device/firmware", token, old)
	if rec.Code != http.StatusOK || rec.Body.String() != img || rec.Header().Get("X-Firmware-Sha256") != u.SHA256 {
		t.Fatalf("download: %d, %d bytes", rec.Code, rec.Body.Len())
	}

	// Put off for a day: no prompt, but still installable; then it's back.
	if code := update("snooze"); code != http.StatusNoContent {
		t.Fatalf("snooze: %d", code)
	}
	if u := event(old); u == nil || u.Prompt {
		t.Fatalf("snoozed update = %+v", u)
	}
	list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer))
	if d := list[0].Update; d == nil || !d.Newer || d.SnoozedUntil == nil || !d.SnoozedUntil.Equal(now.Add(firmwareSnooze)) {
		t.Fatalf("dashboard update = %+v", d)
	}
	if !strings.Contains(readFileT(t, dataDir+"/"+firmwareFn), id) {
		t.Fatal("the snooze wasn't saved")
	}
	now = now.Add(firmwareSnooze + time.Minute)
	if u := event(old); u == nil || !u.Prompt {
		t.Fatalf("update a day later = %+v", u)
	}

	if code := update("install"); code != http.StatusNoContent {
		t.Fatalf("install: %d", code)
	}
	if u := event(old); u == nil || u.Install != now.UnixMilli() {
		t.Fatalf("update after install = %+v", u)
	}

	// A development build is told about the image but never prompted.
	if u := event(map[string]string{"X-Firmware-Version": "70bd3f4-dirty"}); u == nil || u.Prompt {
		t.Fatalf("update for a development build = %+v", u)
	}
	// Once it runs the stored version there is nothing more to say.
	if u := event(map[string]string{"X-Firmware-Version": "1.3.0"}); u != nil {
		t.Fatalf("update when up to date = %+v", u)
	}
	if code := update("install"); code != http.StatusConflict {
		t.Fatalf("install when up to date: %d", code)
	}

	// A later version arrives. The install asked for before was for 1.3.0:
	// this one waits to be asked for itself.
	if rec := do(h, "PUT", "/api/firmware", fakeFirmware("1.4.0"), bearer); rec.Code >= 300 {
		t.Fatalf("upload 1.4.0: %d %s", rec.Code, rec.Body)
	}
	if u := event(map[string]string{"X-Firmware-Version": "1.3.0"}); u == nil || u.Version != "1.4.0" || u.Install != 0 || !u.Prompt {
		t.Fatalf("a new version installed itself: %+v", u)
	}
	now = now.Add(time.Second)
	if code := update("install"); code != http.StatusNoContent {
		t.Fatalf("install 1.4.0: %d", code)
	}
	if u := event(map[string]string{"X-Firmware-Version": "1.3.0"}); u == nil || u.Install != now.UnixMilli() {
		t.Fatalf("update after asking for 1.4.0 = %+v", u)
	}
	if rec := do(h, "PUT", "/api/firmware", fakeFirmware("1.3.0"), bearer); rec.Code >= 300 {
		t.Fatalf("upload 1.3.0 again: %d %s", rec.Code, rec.Body)
	}

	// The image and its details survive a restart.
	st, err := OpenStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := NewServer(t.TempDir(), fakeRenderer{}, WithStore(st))
	if err != nil {
		t.Fatal(err)
	}
	if s2.firmware == nil || s2.firmware.Version != "1.3.0" || string(s2.firmwareImage) != img {
		t.Fatalf("after restart: %+v", s2.firmware)
	}

	if rec := do(h, "DELETE", "/api/firmware", "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if u := event(old); u != nil {
		t.Fatalf("update after delete = %+v", u)
	}
}

func TestFirmwareInstallsItselfWhenAsked(t *testing.T) {
	sign := testReleaseKey(t)
	releases := []fakeRelease{signedRelease(sign, "0.3.0")}
	s, h := releaseServer(t, &releases)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	clock := func(day int, hhmm string) {
		c, _ := time.Parse("15:04", hhmm)
		now = time.Date(2026, 12, 14+day, c.Hour(), c.Minute(), 0, 0, time.UTC)
	}
	id, token := pair(t, h, "Kitchen")
	// The device says it is there, running version v, and hears its update.
	event := func(v string) *eventUpdate {
		t.Helper()
		rec := deviceDo(h, "/api/device/events", token, map[string]string{"X-Firmware-Version": v})
		if rec.Code != http.StatusOK {
			t.Fatalf("events: %d %s", rec.Code, rec.Body)
		}
		return decode[updateEvent](t, rec).Update
	}
	autoAt := func() string {
		t.Helper()
		for _, d := range decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer)) {
			if d.ID == id && d.Update != nil {
				return d.Update.AutoAt
			}
		}
		return ""
	}
	check := func() {
		t.Helper()
		if rec := do(h, "POST", "/api/firmware/check", "", bearer); rec.Code != http.StatusOK {
			t.Fatalf("check: %d %s", rec.Code, rec.Body)
		}
	}
	check()

	// Off until someone turns it on.
	clock(1, "03:10")
	if u := event("0.2.0"); u == nil || u.Install != 0 {
		t.Fatalf("update = %+v", u)
	}
	if n := s.autoInstallDue(); n != 0 || autoAt() != "" {
		t.Fatalf("installed by itself while off: %d asked, autoAt %q", n, autoAt())
	}

	if rec := do(h, "PUT", "/api/firmware/auto-install", `{"enabled":true}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	for _, bad := range []string{`{}`, `{"enabled":true,"time":"3am"}`, `{"time":"25:00"}`} {
		if rec := do(h, "PUT", "/api/firmware/auto-install", bad, bearer); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	rec := do(h, "PUT", "/api/firmware/auto-install", `{"enabled":true,"time":"04:30"}`, bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
	}
	if got := decode[struct{ AutoInstall autoInstall }](t, rec).AutoInstall; got != (autoInstall{Enabled: true, Time: "04:30"}) {
		t.Fatalf("setting = %+v", got)
	}
	if got := autoAt(); got != "04:30" {
		t.Fatalf("the dashboard is told %q", got)
	}

	// Not before the time, nor an hour or more after it.
	for _, at := range []string{"04:29", "05:30", "12:00"} {
		clock(1, at)
		event("0.2.0")
		if n := s.autoInstallDue(); n != 0 {
			t.Fatalf("asked at %s", at)
		}
	}
	// A device that isn't there is not asked; it would take the number it
	// finds on its return as where it starts counting.
	clock(2, "04:40")
	if n := s.autoInstallDue(); n != 0 {
		t.Fatal("asked a device that is offline")
	}
	// At the time, once.
	clock(3, "04:30")
	event("0.2.0")
	if n := s.autoInstallDue(); n != 1 {
		t.Fatalf("asked %d devices, want 1", n)
	}
	if u := event("0.2.0"); u == nil || u.Install != now.UnixMilli() || u.Version != "0.3.0" {
		t.Fatalf("update after the automatic ask = %+v", u)
	}
	if n := s.autoInstallDue(); n != 0 {
		t.Fatal("asked twice")
	}

	// The device downloads it but comes back on the version it had. It isn't
	// sent the same version by itself again, even after the server restarts.
	if rec := deviceDo(h, "/api/device/firmware", token, nil); rec.Code != http.StatusOK {
		t.Fatalf("download: %d", rec.Code)
	}
	s.mu.Lock()
	s.install = map[string]installAsk{}
	s.mu.Unlock()
	clock(4, "04:31")
	event("0.2.0")
	if n := s.autoInstallDue(); n != 0 || autoAt() != "" {
		t.Fatalf("tried a version again that didn't take: %d asked, autoAt %q", n, autoAt())
	}
	// Someone can still install it by hand.
	if rec := do(h, "POST", "/api/devices/"+id+"/update", `{"action":"install"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("install by hand: %d", rec.Code)
	}

	// A later release is a fresh start.
	releases = append(releases, signedRelease(sign, "0.4.0"))
	s.mu.Lock()
	s.releases.CheckedAt = time.Time{}
	s.mu.Unlock()
	check()
	clock(5, "04:45")
	if u := event("0.2.0"); u == nil || u.Version != "0.4.0" || u.Install != 0 {
		t.Fatalf("update for 0.4.0 = %+v", u)
	}
	if n := s.autoInstallDue(); n != 1 {
		t.Fatalf("0.4.0: asked %d devices, want 1", n)
	}
	// A build that isn't a numbered release is left alone, as is a device
	// that is up to date.
	for _, v := range []string{"70bd3f4-dirty", "0.4.0", "0.5.0"} {
		s.mu.Lock()
		s.install = map[string]installAsk{}
		s.mu.Unlock()
		event(v)
		if n := s.autoInstallDue(); n != 0 {
			t.Errorf("asked a device running %s", v)
		}
	}

	// An image without a signature never installs itself.
	if rec := do(h, "PUT", "/api/firmware", fakeFirmware("0.9.0"), bearer); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	if u := event("0.4.0"); u == nil || u.Version != "0.9.0" {
		t.Fatalf("update for the upload = %+v", u)
	}
	if n := s.autoInstallDue(); n != 0 || autoAt() != "" {
		t.Fatalf("an unsigned image installed itself: %d asked, autoAt %q", n, autoAt())
	}

	// The setting survives a restart.
	s2, err := NewServer(t.TempDir(), fakeRenderer{}, WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	if s2.autoInstall != (autoInstall{Enabled: true, Time: "04:30"}) {
		t.Fatalf("after restart: %+v", s2.autoInstall)
	}
	// Turning it off leaves the time alone.
	rec = do(h, "PUT", "/api/firmware/auto-install", `{"enabled":false}`, bearer)
	if got := decode[struct{ AutoInstall autoInstall }](t, rec).AutoInstall; got != (autoInstall{Time: "04:30"}) {
		t.Fatalf("turned off = %+v", got)
	}
}

func TestAutoInstallStartsOff(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star"})
	if s.autoInstall != (autoInstall{Time: defaultAutoInstall}) {
		t.Fatalf("default = %+v", s.autoInstall)
	}
	got := decode[struct{ AutoInstall autoInstall }](t, do(h, "GET", "/api/firmware", "", bearer))
	if got.AutoInstall.Enabled || got.AutoInstall.Time != "03:00" {
		t.Fatalf("GET /api/firmware = %+v", got.AutoInstall)
	}
}
