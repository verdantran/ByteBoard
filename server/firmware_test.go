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
