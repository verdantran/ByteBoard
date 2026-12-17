package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// deviceDo sends a device request over (pretend) TLS.
func deviceDo(h http.Handler, path, token string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.TLS = &tls.ConnectionState{}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func pair(t *testing.T, h http.Handler, name string) (id, token string) {
	t.Helper()
	rec := do(h, "POST", "/api/devices", `{"name":"`+name+`"}`, bearer)
	if rec.Code != http.StatusCreated {
		t.Fatalf("pairing: %d %s", rec.Code, rec.Body)
	}
	v := decode[struct{ ID, Token string }](t, rec)
	if !strings.HasPrefix(v.Token, tokenPrefix) {
		t.Fatalf("token %q", v.Token)
	}
	return v.ID, v.Token
}

func TestDevicePairingAndAuth(t *testing.T) {
	_, h, dataDir := storeServer(t, []string{"a.star", "b.star"})

	if rec := do(h, "POST", "/api/devices", `{"name":"Kitchen"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous pairing: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/devices", `{"name":"  "}`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("blank name: %d", rec.Code)
	}
	id, token := pair(t, h, "Kitchen")

	// Only the hash is stored.
	saved := readFileT(t, dataDir+"/"+devicesFn)
	if strings.Contains(saved, token) || !strings.Contains(saved, hashToken(token)) {
		t.Fatalf("devices.json = %s", saved)
	}

	// The admin password is not a device token, and nor is a made-up one.
	for _, bad := range []string{"", testPassword, tokenPrefix + "00", strings.TrimPrefix(token, tokenPrefix)} {
		if rec := deviceDo(h, "/api/device/next", bad, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: %d", bad, rec.Code)
		}
	}

	// Plain HTTP is refused even with a good token.
	if rec := do(h, "GET", "/api/device/next", "", map[string]string{"Authorization": "Bearer " + token}); rec.Code != http.StatusForbidden {
		t.Fatalf("device over HTTP: %d", rec.Code)
	}

	rec := deviceDo(h, "/api/device/next", token, map[string]string{"X-Firmware-Version": "0.4.0", "X-Device-MAC": "02:00:00:00:00:01"})
	if rec.Code != http.StatusOK || rec.Body.String() != "a.star" || rec.Header().Get(brightnessHeader) != "30" {
		t.Fatalf("next: %d %q brightness %q", rec.Code, rec.Body, rec.Header().Get(brightnessHeader))
	}

	list := decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer))
	if len(list) != 1 || list[0].Name != "Kitchen" || !list[0].Online || list[0].Firmware != "0.4.0" || list[0].MAC != "02:00:00:00:00:01" {
		t.Fatalf("devices = %+v", list)
	}
	if strings.Contains(do(h, "GET", "/api/devices", "", bearer).Body.String(), "tokenHash") {
		t.Fatal("device list leaks token hashes")
	}
	if rec := do(h, "GET", "/api/devices", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous device list: %d", rec.Code)
	}

	// Removing the device revokes its token.
	if rec := do(h, "DELETE", "/api/devices/"+id, "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", rec.Code)
	}
	if rec := deviceDo(h, "/api/device/next", token, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d", rec.Code)
	}
}

func TestDevicesSurviveRestart(t *testing.T) {
	dir, dataDir := t.TempDir(), t.TempDir()
	writeFile(t, dir+"/a.star", "")
	open := func() http.Handler {
		st, err := OpenStore(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewServer(dir, fakeRenderer{}, WithStore(st))
		if err != nil {
			t.Fatal(err)
		}
		return s.Routes(NewAuth(testPassword))
	}
	_, token := pair(t, open(), "Hall")
	if rec := deviceDo(open(), "/api/device/next", token, nil); rec.Code != http.StatusOK {
		t.Fatalf("after restart: %d", rec.Code)
	}
}

func TestDeviceEvents(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})
	_, token := pair(t, h, "Kitchen")

	// No version: the state comes back at once.
	first := decode[DeviceState](t, deviceDo(h, "/api/device/events", token, nil))
	if first.Brightness != 30 || first.Display != defaultDisplay() || first.Version == 0 {
		t.Fatalf("first state = %+v", first)
	}
	// The version the device has is current, so the request waits; a
	// settings change wakes it.
	got := make(chan DeviceState, 1)
	go func() {
		got <- decode[DeviceState](t, deviceDo(h, "/api/device/events?v="+itoa(first.Version), token, nil))
	}()
	waitForWaiting(t, s)
	settings := `{"brightness":60,"quietHours":{"enabled":false,"start":"23:00","end":"07:00","brightness":5},` +
		`"display":{"dwellSeconds":20,"maxHoldSeconds":90,"transition":"dissolve","transitionMs":800}}`
	if rec := do(h, "PUT", "/api/settings", settings, bearer); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	var second DeviceState
	select {
	case second = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("events request was not woken by a settings change")
	}
	want := Display{DwellSeconds: 20, MaxHoldSeconds: 90, Transition: "dissolve", TransitionMs: 800, Splash: "plasma"}
	if second.Version <= first.Version || second.Brightness != 60 || second.Display != want {
		t.Fatalf("after settings: %+v", second)
	}

	// Skip renders the next app, bumps Advance, and /next hands the device
	// that same frame rather than moving the rotation on again.
	go func() {
		got <- decode[DeviceState](t, deviceDo(h, "/api/device/events?v="+itoa(second.Version), token, nil))
	}()
	waitForWaiting(t, s)
	skipped := decode[appView](t, do(h, "POST", "/api/apps/skip", "", bearer))
	third := <-got
	if third.Advance == second.Advance {
		t.Fatalf("skip didn't advance: %+v", third)
	}
	if rec := deviceDo(h, "/api/device/next", token, nil); rec.Header().Get("X-App-Id") != skipped.ID {
		t.Fatalf("next after skip = %s, want %s", rec.Header().Get("X-App-Id"), skipped.ID)
	}
	if rec := deviceDo(h, "/api/device/next", token, nil); rec.Header().Get("X-App-Id") == skipped.ID {
		t.Fatal("the queued frame was served twice")
	}
}

func TestDeviceEventsFollowSchedule(t *testing.T) {
	now := at(1, "22:59")
	s, h := routineServer(t, &now)
	_, token := pair(t, h, "Bedroom")
	quiet := `{"brightness":50,"quietHours":{"enabled":true,"start":"23:00","end":"07:00","brightness":3}}`
	if rec := do(h, "PUT", "/api/settings", quiet, bearer); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	before := decode[DeviceState](t, deviceDo(h, "/api/device/events", token, nil))
	if before.Brightness != 50 {
		t.Fatalf("before quiet hours: %+v", before)
	}
	// Quiet hours begin: the next check reports it without any request
	// having changed anything.
	s.mu.Lock()
	now = at(1, "23:00")
	s.mu.Unlock()
	after := decode[DeviceState](t, deviceDo(h, "/api/device/events?v="+itoa(before.Version), token, nil))
	if after.Brightness != 3 || after.Version == before.Version {
		t.Fatalf("in quiet hours: %+v", after)
	}
	// A partial PUT (an older dashboard) keeps the display settings.
	if got := decode[Settings](t, do(h, "GET", "/api/settings", "", nil)); got.Display != defaultDisplay() {
		t.Fatalf("display after partial PUT = %+v", got.Display)
	}
}

func TestDeviceEventsEndWithClient(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star"})
	_, token := pair(t, h, "Kitchen")
	st := decode[DeviceState](t, deviceDo(h, "/api/device/events", token, nil))

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/api/device/events?v="+itoa(st.Version), nil).WithContext(ctx)
	req.TLS = &tls.ConnectionState{}
	req.Header.Set("Authorization", "Bearer "+token)
	done := make(chan struct{})
	go func() { h.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
	waitForWaiting(t, s)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("events request outlived its client")
	}
}

func TestDisplayValidation(t *testing.T) {
	_, h, _ := storeServer(t, nil)
	base := `{"brightness":30,"quietHours":{"start":"23:00","end":"07:00","brightness":5},"display":`
	for _, d := range []string{
		`{"dwellSeconds":1,"maxHoldSeconds":60,"transition":"random","transitionMs":500}`,
		`{"dwellSeconds":10,"maxHoldSeconds":5000,"transition":"random","transitionMs":500}`,
		`{"dwellSeconds":120,"maxHoldSeconds":60,"transition":"random","transitionMs":500}`,
		`{"dwellSeconds":10,"maxHoldSeconds":60,"transition":"spin","transitionMs":500}`,
		`{"dwellSeconds":10,"maxHoldSeconds":60,"transition":"none","transitionMs":-1}`,
		`{"dwellSeconds":10,"maxHoldSeconds":60,"transition":"none","transitionMs":500,"splash":"lava"}`,
	} {
		if rec := do(h, "PUT", "/api/settings", base+d+"}", bearer); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", d, rec.Code)
		}
	}
}

func TestSplashSetting(t *testing.T) {
	_, h, _ := storeServer(t, nil)
	if got := decode[Settings](t, do(h, "GET", "/api/settings", "", nil)); got.Display.Splash != "plasma" {
		t.Fatalf("default splash = %q", got.Display.Splash)
	}
	body := `{"display":{"dwellSeconds":10,"maxHoldSeconds":60,"transition":"random","transitionMs":500,"splash":"fire"}}`
	if rec := do(h, "PUT", "/api/settings", body, bearer); rec.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	if got := decode[Settings](t, do(h, "GET", "/api/settings", "", nil)); got.Display.Splash != "fire" || got.Brightness != 30 {
		t.Fatalf("after PUT: %+v", got)
	}
	// Settings saved before splash existed load with the default.
	var st Settings = defaultSettings()
	if err := json.Unmarshal([]byte(`{"brightness":40,"display":{"dwellSeconds":15,"maxHoldSeconds":60,"transition":"push","transitionMs":500}}`), &st); err != nil {
		t.Fatal(err)
	}
	if st.Display.Splash != "plasma" || st.Display.DwellSeconds != 15 {
		t.Fatalf("old settings = %+v", st.Display)
	}
}

func TestTLSCertificatePersists(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cert, certPEM, err := st.LoadOrCreateTLS()
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := st.LoadOrCreateTLS()
	if err != nil {
		t.Fatal(err)
	}
	if Fingerprint(cert.Certificate[0]) != Fingerprint(again.Certificate[0]) {
		t.Fatal("certificate changed between loads")
	}
	block, _ := pem.Decode(certPEM)
	x, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if !x.NotBefore.Before(time.Now().Add(-time.Hour)) || x.NotAfter.Before(time.Now().AddDate(20, 0, 0)) {
		t.Fatalf("validity %v to %v", x.NotBefore, x.NotAfter)
	}
	if info, err := st.root.Stat(tlsKeyFn); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", info.Mode(), err)
	}
	// A real handshake works when the client pins exactly this certificate.
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(x)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: pool, InsecureSkipVerify: true, // name isn't checked: the device pins the certificate itself
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if Fingerprint(raw[0]) != Fingerprint(cert.Certificate[0]) {
				t.Fatal("unexpected certificate")
			}
			return nil
		},
	}}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

// --- helpers

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func readFileT(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// waitForWaiting blocks until some events request is being held.
func waitForWaiting(t *testing.T, s *Server) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		n := 0
		for _, st := range s.deviceStatus {
			n += st.Waiting
		}
		s.mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no events request started waiting")
}

func TestDarkMatrixRestsWhenAsked(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})
	_, token := pair(t, h, "Kitchen")
	next := func(screen string) string {
		t.Helper()
		rec := deviceDo(h, "/api/device/next", token, map[string]string{"X-Screen": screen})
		if rec.Code != http.StatusOK {
			t.Fatalf("next: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	set := func(body string) {
		t.Helper()
		if rec := do(h, "PUT", "/api/settings", body, bearer); rec.Code >= 300 {
			t.Fatalf("settings: %d %s", rec.Code, rec.Body)
		}
	}
	display := func(idle bool) string {
		return fmt.Sprintf(`"display":{"dwellSeconds":10,"maxHoldSeconds":60,"transition":"random","transitionMs":500,"splash":"plasma","idleWhenDark":%v}`, idle)
	}

	// Off by default: a dark panel is still served the rotation.
	if a, b := next("off"), next("off"); a != "a.star" || b != "b.star" {
		t.Fatalf("setting off: %q then %q", a, b)
	}

	// On: with the panel turned off, or at 0%, the same frame and no render.
	set(`{` + display(true) + `}`)
	if st := decode[DeviceState](t, deviceDo(h, "/api/device/events", token, nil)); !st.Display.IdleWhenDark {
		t.Fatal("the device isn't told to rest")
	}
	if a, b := next("off"), next("off"); a != "b.star" || b != "b.star" {
		t.Fatalf("panel off: %q then %q, want b.star twice", a, b)
	}
	if got := next("on"); got != "c.star" {
		t.Fatalf("panel on: %q, want c.star", got)
	}
	set(`{"brightness":0,` + display(true) + `}`)
	if a, b := next("on"), next("on"); a != "c.star" || b != "c.star" {
		t.Fatalf("0%%: %q then %q, want c.star twice", a, b)
	}
	if _, body := execute(t, h); body != "c.star" {
		t.Fatalf("unpaired at 0%%: %q, want c.star", body)
	}
	// A skip from the dashboard still gets through.
	if rec := do(h, "POST", "/api/apps/skip", "", bearer); rec.Code >= 300 {
		t.Fatalf("skip: %d %s", rec.Code, rec.Body)
	}
	if got := next("on"); got != "a.star" {
		t.Fatalf("after a skip: %q, want a.star", got)
	}

	// Lit again: the rotation carries on.
	set(`{"brightness":40,` + display(true) + `}`)
	if got := next("on"); got != "b.star" {
		t.Fatalf("lit again: %q, want b.star", got)
	}
}
