package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// press reports a button press as the device would, over (pretend) TLS.
func press(s *Server, h http.Handler, token, query string, hdr map[string]string) *httptest.ResponseRecorder {
	// Presses in a test come faster than a finger could: forget the last one.
	s.mu.Lock()
	clear(s.lastPress)
	s.mu.Unlock()
	req := httptest.NewRequest("POST", "/api/device/button?"+query, nil)
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func setButtons(t *testing.T, h http.Handler, id, body string) {
	t.Helper()
	if rec := do(h, "PUT", "/api/devices/"+id+"/buttons", body, bearer); rec.Code != http.StatusOK {
		t.Fatalf("setting buttons %s: %d %s", body, rec.Code, rec.Body)
	}
}

func TestButtonAssignmentsReachTheDevice(t *testing.T) {
	_, h, dataDir := storeServer(t, []string{"a.star", "b.star"})
	id, token := pair(t, h, "Kitchen")

	first := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	if first.Buttons.Short.Action != "none" || first.Buttons.Long.Action != "none" {
		t.Fatalf("a new device's buttons = %+v", first.Buttons)
	}

	for body, want := range map[string]int{
		`{"short":{"action":"dance"}}`:                             http.StatusBadRequest,
		`{"short":{"action":"favourite","app":"local/nope.star"}}`: http.StatusBadRequest,
		`{"short":{"action":"playlist","playlist":"nope"}}`:        http.StatusBadRequest,
		`{"long":{"action":"timer","minutes":500}}`:                http.StatusBadRequest,
	} {
		if rec := do(h, "PUT", "/api/devices/"+id+"/buttons", body, bearer); rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
	if rec := do(h, "PUT", "/api/devices/"+id+"/buttons", `{}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/devices/nope/buttons", `{}`, bearer); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown device: %d", rec.Code)
	}

	setButtons(t, h, id, `{"short":{"action":"pause"},"long":{"action":"timer"}}`)
	second := decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(first.Version), token, nil))
	if second.Version == first.Version {
		t.Fatal("changing the buttons didn't reach the device")
	}
	if second.Buttons.Short.Action != "pause" || second.Buttons.Long.Action != "timer" || second.Buttons.Long.Minutes != defaultTimerMinutes {
		t.Fatalf("buttons on the device = %+v", second.Buttons)
	}
	// Saved, and listed for the dashboard.
	if saved := readFileT(t, filepath.Join(dataDir, devicesFn)); !strings.Contains(saved, `"pause"`) {
		t.Fatalf("devices.json = %s", saved)
	}
	list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer))
	if len(list) != 1 || list[0].Buttons.Short.Action != "pause" {
		t.Fatalf("device list = %+v", list)
	}
}

func TestButtonPressesNeedADevice(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star"})
	_, token := pair(t, h, "Kitchen")

	req := httptest.NewRequest("POST", "/api/device/button?press=up", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("press over plain HTTP: %d", rec.Code)
	}
	if rec := press(s, h, "bbd_"+strings.Repeat("0", 48), "press=up", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("press with an unknown token: %d", rec.Code)
	}
	if rec := press(s, h, token, "press=sideways", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown press: %d", rec.Code)
	}
	// Two presses in quick succession: the second is ignored.
	if rec := press(s, h, token, "press=up", nil); rec.Code != http.StatusOK {
		t.Fatalf("first press: %d %s", rec.Code, rec.Body)
	}
	req = httptest.NewRequest("POST", "/api/device/button?press=up", nil)
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("a second press straight after: %d", rec.Code)
	}
}

func TestButtonPlayback(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})
	id, token := pair(t, h, "Kitchen")
	next := func() string {
		t.Helper()
		rec := deviceDo(h, "/api/device/next", token, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("next: %d %s", rec.Code, rec.Body)
		}
		return rec.Header().Get("X-App-Id")
	}
	first := next()

	// UP skips: the device is told to fetch now and gets the next app.
	before := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	if rec := press(s, h, token, "press=up", nil); rec.Code != http.StatusOK {
		t.Fatalf("up: %d %s", rec.Code, rec.Body)
	}
	after := decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(before.Version), token, nil))
	if after.Advance == before.Advance {
		t.Fatal("a skip from the button didn't tell the device to fetch")
	}
	second := next()
	if second == first {
		t.Fatalf("skip stayed on %s", first)
	}

	// Pause holds the app; a skip still moves, and the pause then holds that.
	setButtons(t, h, id, `{"short":{"action":"pause"},"long":{"action":"back"}}`)
	if got := decode[buttonReply](t, press(s, h, token, "press=short", nil)); got.Title != "PAUSED" || got.Icon != "pause" {
		t.Fatalf("pause said %+v", got)
	}
	if got := next(); got != second {
		t.Fatalf("paused, but moved from %s to %s", second, got)
	}
	if st := decode[statusView](t, do(h, "GET", "/api/status", "", nil)); !st.Paused {
		t.Fatal("status doesn't say paused")
	}
	press(s, h, token, "press=up", nil)
	third := next()
	if third == second || next() != third {
		t.Fatalf("skip while paused: %s then %s", second, third)
	}

	// Long press: back to the app before.
	if rec := press(s, h, token, "press=long", nil); rec.Code != http.StatusOK {
		t.Fatalf("back: %d %s", rec.Code, rec.Body)
	}
	if got := next(); got != second {
		t.Fatalf("back showed %s, want %s", got, second)
	}

	// The dashboard can resume.
	if rec := do(h, "PUT", "/api/playback", `{"paused":false}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body)
	}
	if got := next(); got == second {
		t.Fatal("resumed, but still holding")
	}

	// A press the device handled itself is only noted.
	setButtons(t, h, id, `{"short":{"action":"pause"},"long":{"action":"screen"}}`)
	if got := decode[buttonReply](t, press(s, h, token, "press=long&did=screen", map[string]string{"X-Screen": "off"})); got.Text != "" {
		t.Fatalf("a reported press said %+v", got)
	}
	if st := decode[statusView](t, do(h, "GET", "/api/status", "", nil)); st.Paused {
		t.Fatal("a reported press ran an action")
	}
	list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer))
	if !list[0].ScreenOff {
		t.Fatal("the device said its screen is off, but the list doesn't")
	}
	// Waking it from the dashboard changes the wake counter it watches.
	ev := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	if rec := do(h, "POST", "/api/devices/"+id+"/wake", "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("wake: %d %s", rec.Code, rec.Body)
	}
	woke := decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(ev.Version), token, nil))
	if woke.Wake == ev.Wake {
		t.Fatal("wake didn't reach the device")
	}
}

func TestButtonShowsAnAppAndItsName(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})
	id, token := pair(t, h, "Kitchen")
	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))
	fav := apps[2].ID
	setButtons(t, h, id, `{"short":{"action":"favourite","app":"`+fav+`"},"long":{"action":"name"}}`)
	if rec := press(s, h, token, "press=short", nil); rec.Code != http.StatusOK {
		t.Fatalf("favourite: %d %s", rec.Code, rec.Body)
	}
	if got := deviceDo(h, "/api/device/next", token, nil).Header().Get("X-App-Id"); got != fav {
		t.Fatalf("favourite showed %s, want %s", got, fav)
	}
	got := decode[buttonReply](t, press(s, h, token, "press=long", nil))
	if got.Title != "SHOWING" || got.Text != apps[2].Name {
		t.Fatalf("name said %+v, want %s", got, apps[2].Name)
	}
}

func TestButtonPlaylists(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star"})
	id, token := pair(t, h, "Kitchen")
	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))
	mk := func(name, app string) string {
		rec := do(h, "POST", "/api/playlists", `{"name":"`+name+`","apps":["`+app+`"]}`, bearer)
		if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("creating a playlist: %d %s", rec.Code, rec.Body)
		}
		return decode[Playlist](t, rec).ID
	}
	one, two := mk("Morning", apps[0].ID), mk("Evening", apps[1].ID)
	active := func() string { return decode[Playlists](t, do(h, "GET", "/api/playlists", "", nil)).Active }

	setButtons(t, h, id, `{"short":{"action":"playlist","playlist":"`+two+`"},"long":{"action":"nextPlaylist"}}`)
	if got := decode[buttonReply](t, press(s, h, token, "press=short", nil)); got.Text != "Evening" || active() != two {
		t.Fatalf("start: %+v, active %q", got, active())
	}
	if got := decode[buttonReply](t, press(s, h, token, "press=short", nil)); got.Text != "All apps" || active() != "" {
		t.Fatalf("stop: %+v, active %q", got, active())
	}
	// Next playlist: each in turn, then back to everything.
	for _, want := range []string{one, two, ""} {
		press(s, h, token, "press=long", nil)
		if active() != want {
			t.Fatalf("next playlist: active %q, want %q", active(), want)
		}
	}
}

func TestButtonBrightnessHoldsUntilTheScheduleChanges(t *testing.T) {
	now := at(1, "20:00")
	s, h := routineServer(t, &now)
	id, token := pair(t, h, "Bedroom")
	settings := `{"brightness":30,"quietHours":{"enabled":true,"start":"23:00","end":"07:00","brightness":4}}`
	if rec := do(h, "PUT", "/api/settings", settings, bearer); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	brightness := func() int {
		return decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil)).Brightness
	}
	setButtons(t, h, id, `{"short":{"action":"brightness"},"long":{"action":"night"}}`)

	// Each press steps up from where it is, then wraps round.
	for _, want := range []int{60, 100, 10, 30, 60} {
		got := decode[buttonReply](t, press(s, h, token, "press=short", nil))
		if brightness() != want || got.Text != itoa(int64(want))+"%" || got.Level == nil || *got.Level != want {
			t.Fatalf("brightness %d (said %+v), want %d", brightness(), got, want)
		}
	}
	st := decode[statusView](t, do(h, "GET", "/api/status", "", nil))
	if st.Schedule.Override != "button" || st.Schedule.Brightness != 60 {
		t.Fatalf("status schedule = %+v", st.Schedule)
	}
	// The saved setting is untouched.
	if got := decode[Settings](t, do(h, "GET", "/api/settings", "", nil)); got.Brightness != 30 {
		t.Fatalf("saved brightness = %d", got.Brightness)
	}

	// Night mode uses the quiet-hours level, and toggles.
	press(s, h, token, "press=long", nil)
	if brightness() != 4 {
		t.Fatalf("night mode: %d", brightness())
	}
	press(s, h, token, "press=long", nil)
	if brightness() != 30 {
		t.Fatalf("night mode off: %d", brightness())
	}

	// A choice from the button lasts until the schedule next changes.
	press(s, h, token, "press=short", nil)
	if brightness() != 60 {
		t.Fatalf("before quiet hours: %d", brightness())
	}
	s.mu.Lock()
	now = at(1, "23:00")
	s.mu.Unlock()
	if brightness() != 4 {
		t.Fatalf("quiet hours began, but brightness is %d", brightness())
	}
	s.mu.Lock()
	now = at(2, "07:00")
	s.mu.Unlock()
	if brightness() != 30 {
		t.Fatalf("after quiet hours: %d, want the saved 30", brightness())
	}

	// The dashboard can clear it too.
	press(s, h, token, "press=short", nil)
	if rec := do(h, "DELETE", "/api/brightness/override", "", bearer); rec.Code != http.StatusNoContent || brightness() != 30 {
		t.Fatalf("clearing: %d, brightness %d", rec.Code, brightness())
	}
}

func secureDo(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Authorization", "Bearer "+testPassword)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWifiCodeGoesStraightToTheDevice(t *testing.T) {
	s, h, dataDir := storeServer(t, []string{"a.star"})
	id, token := pair(t, h, "Hall")
	const secret = "correct horse battery"
	// No press shows the code yet: it is refused, as the device wouldn't keep it.
	if rec := secureDo(h, "PUT", "/api/devices/"+id+"/wifi-code", `{"ssid":"Guests","password":"x"}`); rec.Code != http.StatusConflict {
		t.Fatalf("no press shows the code: %d %s", rec.Code, rec.Body)
	}
	setButtons(t, h, id, `{"short":{"action":"wifi"}}`)
	body := `{"name":"Our WiFi","ssid":"Guests","password":"` + secret + `"}`
	path := "/api/devices/" + id + "/wifi-code"

	// From a remote browser over plain HTTP: refused before anything is held.
	plain := httptest.NewRequest("PUT", path, strings.NewReader(body))
	plain.RemoteAddr = "203.0.113.9:5000"
	plain.Header.Set("Authorization", "Bearer "+testPassword)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, plain)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("over plain HTTP: %d", rec.Code)
	}
	if rec := secureDo(h, "PUT", path, `{"ssid":"Guests","password":"pässword"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a password the matrix can't draw: %d", rec.Code)
	}
	if rec := secureDo(h, "PUT", path, `{"name":"Much too long","ssid":"Guests","password":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a display name that doesn't fit: %d", rec.Code)
	}
	// The device isn't connected: nothing is held for later.
	if rec := secureDo(h, "PUT", path, body); rec.Code != http.StatusConflict {
		t.Fatalf("device offline: %d %s", rec.Code, rec.Body)
	}
	s.mu.Lock()
	held := len(s.pendingWifi)
	s.mu.Unlock()
	if held != 0 {
		t.Fatal("a code was held for a device that isn't connected")
	}
	if rec := deviceDo(h, "/api/device/wifi-code", token, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("collecting with nothing waiting: %d", rec.Code)
	}

	// Connected: the device is told one is waiting, collects it once, and
	// reports the id it was given; only then does the dashboard hear "saved".
	first := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	events := make(chan deviceEvent, 1)
	go func() {
		events <- decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(first.Version), token, nil))
	}()
	waitForWaiting(t, s)
	saved := make(chan int, 1)
	go func() { saved <- secureDo(h, "PUT", path, body).Code }()

	var ev deviceEvent
	select {
	case ev = <-events:
	case <-time.After(3 * time.Second):
		t.Fatal("the device wasn't told a code is waiting")
	}
	if ev.WifiCode != "pending" {
		t.Fatalf("event = %+v", ev)
	}
	select {
	case code := <-saved:
		t.Fatalf("the dashboard heard %d before the device confirmed", code)
	case <-time.After(150 * time.Millisecond):
	}
	got := decode[struct{ ID, Name, SSID, Password string }](t, deviceDo(h, "/api/device/wifi-code", token, nil))
	if got.Name != "Our WiFi" || got.SSID != "Guests" || got.Password != secret || got.ID == "" {
		t.Fatalf("collected %+v", got)
	}
	if rec := deviceDo(h, "/api/device/wifi-code", token, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("collecting twice: %d %s", rec.Code, rec.Body)
	}
	// The device's next request says which code it holds.
	deviceDo(h, "/api/device/next", token, map[string]string{"X-Wifi-Code": got.ID})
	select {
	case code := <-saved:
		if code != http.StatusNoContent {
			t.Fatalf("saving: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the dashboard never heard that the device stored the code")
	}

	// Nothing of it is left on the server: not in memory, not on disk.
	s.mu.Lock()
	held = len(s.pendingWifi)
	s.mu.Unlock()
	if held != 0 {
		t.Fatal("the code is still held after the device collected it")
	}
	filepath.WalkDir(dataDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) || strings.Contains(string(b), "Guests") {
				t.Errorf("%s contains the WiFi code", p)
			}
		}
		return nil
	})
	list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer))
	if !list[0].WifiCode {
		t.Fatal("the device list doesn't say a code is set")
	}
	if strings.Contains(do(h, "GET", "/api/devices", "", bearer).Body.String(), secret) {
		t.Fatal("the device list contains the password")
	}

	// Another device can't collect a code meant for this one.
	_, other := pair(t, h, "Other")
	ev = decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	go func() {
		events <- decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(ev.Version), token, map[string]string{"X-Wifi-Code": got.ID}))
	}()
	waitForWaiting(t, s)
	go func() { saved <- secureDo(h, "DELETE", path, "").Code }()
	<-events
	if rec := deviceDo(h, "/api/device/wifi-code", other, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("another device collected it: %d %s", rec.Code, rec.Body)
	}
	// Removing works the same way: the device is told to clear, and says "none".
	cleared := decode[struct {
		ID    string
		Clear bool
	}](t, deviceDo(h, "/api/device/wifi-code", token, nil))
	if !cleared.Clear {
		t.Fatalf("clear = %+v", cleared)
	}
	deviceDo(h, "/api/device/next", token, map[string]string{"X-Wifi-Code": "none"})
	if code := <-saved; code != http.StatusNoContent {
		t.Fatalf("removing: %d", code)
	}
	if list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer)); list[0].WifiCode {
		t.Fatal("the device list still says a code is set")
	}
}

func TestOrientationReachesTheDevice(t *testing.T) {
	_, h, dataDir := storeServer(t, []string{"a.star"})
	id, token := pair(t, h, "Shelf")
	path := "/api/devices/" + id + "/orientation"

	first := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	if first.Orientation != "normal" {
		t.Fatalf("a new device's orientation = %q", first.Orientation)
	}
	if rec := do(h, "PUT", path, `{"orientation":"sideways"}`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown orientation: %d", rec.Code)
	}
	if rec := do(h, "PUT", path, `{"orientation":"auto"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/devices/nope/orientation", `{"orientation":"auto"}`, bearer); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown device: %d", rec.Code)
	}
	if rec := do(h, "PUT", path, `{"orientation":"auto"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("auto: %d %s", rec.Code, rec.Body)
	}
	// The device hears at once, and says which way up it is drawing.
	second := decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(first.Version), token, map[string]string{"X-Flipped": "1"}))
	if second.Version == first.Version || second.Orientation != "auto" {
		t.Fatalf("after auto: %+v", second)
	}
	list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer))
	if list[0].Orientation != "auto" || !list[0].Flipped {
		t.Fatalf("device list = %+v", list[0])
	}
	if saved := readFileT(t, filepath.Join(dataDir, devicesFn)); !strings.Contains(saved, `"orientation": "auto"`) && !strings.Contains(saved, `"orientation":"auto"`) {
		t.Fatalf("devices.json = %s", saved)
	}
}

func TestPauseEndsWhenNoButtonPauses(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star"})
	id, token := pair(t, h, "Kitchen")
	setButtons(t, h, id, `{"short":{"action":"pause"},"long":{"action":"night"}}`)
	deviceDo(h, "/api/device/next", token, nil)
	if rec := press(s, h, token, "press=short", nil); rec.Code != http.StatusOK {
		t.Fatalf("pause press: %d %s", rec.Code, rec.Body)
	}
	if rec := press(s, h, token, "press=long", nil); rec.Code != http.StatusOK {
		t.Fatalf("night press: %d %s", rec.Code, rec.Body)
	}
	state := func() (bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.paused, s.override != nil
	}
	if paused, night := state(); !paused || !night {
		t.Fatalf("after the presses: paused %v, night %v", paused, night)
	}

	// Still a pause button: saving other changes leaves the pause alone.
	setButtons(t, h, id, `{"short":{"action":"pause"},"long":{"action":"status"}}`)
	if paused, night := state(); !paused || night {
		t.Fatalf("pause kept, night dropped: paused %v, night %v", paused, night)
	}
	// No button can resume it now, so it resumes.
	setButtons(t, h, id, `{"short":{"action":"screen"},"long":{"action":"status"}}`)
	if paused, _ := state(); paused {
		t.Fatal("still paused with no pause button")
	}
}
