package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func authServer(t *testing.T, password string) http.Handler {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "clock", "clock.star"), "")
	writeFile(t, filepath.Join(dir, "clock", "config.json"), `[{"id":"api_key","value":"s3cret"}]`)
	s, err := NewServer(dir, fakeRenderer{})
	if err != nil {
		t.Fatal(err)
	}
	return s.Routes(NewAuth(password))
}

func do(h http.Handler, method, path, body string, hdr map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRescanRequiresAuth(t *testing.T) {
	h := authServer(t, testPassword)
	if rec := do(h, "POST", "/api/rescan", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no auth: status %d, want 401", rec.Code)
	}
	if rec := do(h, "POST", "/api/rescan", "", map[string]string{"Authorization": "Bearer " + testPassword}); rec.Code != http.StatusOK {
		t.Fatalf("bearer: status %d, want 200", rec.Code)
	}
	if rec := do(h, "GET", "/api/rescan", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET rescan: status %d, want 405", rec.Code)
	}
}

func TestDisabledWithoutPassword(t *testing.T) {
	h := authServer(t, "")
	// An empty bearer must not match an unset password.
	if rec := do(h, "POST", "/api/rescan", "", map[string]string{"Authorization": "Bearer "}); rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
	if rec := do(h, "POST", "/api/login", `{"password":""}`, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("login status %d, want 403", rec.Code)
	}
}

func TestLoginSessionLogout(t *testing.T) {
	h := authServer(t, testPassword)

	start := time.Now()
	if rec := do(h, "POST", "/api/login", `{"password":"nope"}`, nil); rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("wrong password: status %d, cookies %v", rec.Code, rec.Result().Cookies())
	}
	if time.Since(start) < failureDelay {
		t.Fatal("failed login returned without delay")
	}

	rec := do(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status %d", rec.Code)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || len(cookie.Value) != 64 {
		t.Fatalf("bad session cookie: %+v", cookie)
	}

	if rec := do(h, "POST", "/api/rescan", "", nil, cookie); rec.Code != http.StatusOK {
		t.Fatalf("rescan with session: status %d", rec.Code)
	}
	var sess map[string]bool
	json.Unmarshal(do(h, "GET", "/api/session", "", nil, cookie).Body.Bytes(), &sess)
	if !sess["enabled"] || !sess["authenticated"] {
		t.Fatalf("session = %v", sess)
	}

	do(h, "POST", "/api/logout", "", nil, cookie)
	if rec := do(h, "POST", "/api/rescan", "", nil, cookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout: status %d, want 401", rec.Code)
	}
}

func TestSessionExpires(t *testing.T) {
	a := NewAuth(testPassword)
	now := time.Now()
	a.now = func() time.Time { return now }
	token, err := a.newSession(sessionTTL)
	if err != nil {
		t.Fatal(err)
	}
	if !a.validSession(token) {
		t.Fatal("fresh session invalid")
	}
	now = now.Add(sessionTTL + time.Minute)
	if a.validSession(token) {
		t.Fatal("expired session still valid")
	}
}

func TestCrossOriginBlocked(t *testing.T) {
	h := authServer(t, testPassword)
	hdr := map[string]string{"Authorization": "Bearer " + testPassword, "Sec-Fetch-Site": "cross-site"}
	if rec := do(h, "POST", "/api/rescan", "", hdr); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST: status %d, want 403", rec.Code)
	}
	hdr = map[string]string{"Origin": "https://evil.example"}
	if rec := do(h, "POST", "/api/login", `{"password":"`+testPassword+`"}`, hdr); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin login: status %d, want 403", rec.Code)
	}
}

func TestConfigHiddenUnlessSignedIn(t *testing.T) {
	h := authServer(t, testPassword)
	for _, path := range []string{"/api/apps"} {
		body := do(h, "GET", path, "", nil).Body.String()
		if strings.Contains(body, "s3cret") || !strings.Contains(body, `"hasConfig":true`) {
			t.Fatalf("anonymous %s leaked config or lost hasConfig: %s", path, body)
		}
		body = do(h, "GET", path, "", map[string]string{"Authorization": "Bearer " + testPassword}).Body.String()
		if !strings.Contains(body, "s3cret") {
			t.Fatalf("authenticated %s missing config: %s", path, body)
		}
	}
}

func TestFailedListHidesConfig(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "clock", "clock.star"), "")
	writeFile(t, filepath.Join(dir, "clock", "config.json"), `[{"id":"api_key","value":"s3cret"}]`)
	s, err := NewServer(dir, fakeRenderer{fail: map[string]bool{"clock.star": true}})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes(NewAuth(testPassword))
	do(h, "GET", "/api/apps/execute", "", nil)

	body := do(h, "GET", "/api/apps/failed", "", nil).Body.String()
	// What the app printed may hold its settings too, so that is hidden as well.
	if strings.Contains(body, "s3cret") || strings.Contains(body, "boom") || !strings.Contains(body, hiddenRenderError) {
		t.Fatalf("anonymous failed list: %s", body)
	}
	body = do(h, "GET", "/api/apps/failed", "", map[string]string{"Authorization": "Bearer " + testPassword}).Body.String()
	if !strings.Contains(body, "s3cret") || !strings.Contains(body, `"error":"boom"`) {
		t.Fatalf("authenticated failed list missing config or error: %s", body)
	}
}

func TestRememberMe(t *testing.T) {
	h := authServer(t, testPassword)
	for _, c := range []struct {
		body    string
		maxAge  int
		session time.Duration
	}{
		{`{"password":"` + testPassword + `","remember":true}`, int(sessionTTL.Seconds()), sessionTTL},
		{`{"password":"` + testPassword + `"}`, 0, shortTTL},
	} {
		rec := do(h, "POST", "/api/login", c.body, nil)
		cookies := rec.Result().Cookies()
		if rec.Code != http.StatusOK || len(cookies) != 1 {
			t.Fatalf("login %s: %d, %d cookies", c.body, rec.Code, len(cookies))
		}
		if cookies[0].MaxAge != c.maxAge {
			t.Errorf("login %s: cookie MaxAge = %d, want %d", c.body, cookies[0].MaxAge, c.maxAge)
		}
	}
}

func TestShortSessionExpires(t *testing.T) {
	a := NewAuth(testPassword)
	now := time.Now()
	a.now = func() time.Time { return now }
	token, _ := a.newSession(shortTTL)
	now = now.Add(shortTTL - time.Minute)
	if !a.validSession(token) {
		t.Fatal("short session expired early")
	}
	now = now.Add(2 * time.Minute)
	if a.validSession(token) {
		t.Fatal("short session outlived its 12 hours")
	}
}

// A wrong password sent as a bearer token must not be a faster way to guess
// than the login: after one, bearer passwords are refused for a second.
func TestBearerGuessesAreLimited(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.star"), "")
	s, err := NewServer(dir, fakeRenderer{})
	if err != nil {
		t.Fatal(err)
	}
	auth := NewAuth(testPassword)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	auth.bearerClock = func() time.Time { return now }
	h := s.Routes(auth)
	try := func(pw string) int {
		return do(h, "POST", "/api/rescan", "", map[string]string{"Authorization": "Bearer " + pw}).Code
	}
	if code := try(testPassword); code != http.StatusOK {
		t.Fatalf("right password: %d", code)
	}
	if code := try("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	// Within the second even the right one is refused, so a guesser learns nothing.
	if code := try(testPassword); code != http.StatusUnauthorized {
		t.Fatalf("right password straight after a wrong one: %d, want 401", code)
	}
	if got := decode[map[string]bool](t, do(h, "GET", "/api/session", "", map[string]string{"Authorization": "Bearer " + testPassword})); got["authenticated"] {
		t.Fatal("/api/session confirmed a password during the wait")
	}
	now = now.Add(failureDelay)
	if code := try(testPassword); code != http.StatusOK {
		t.Fatalf("right password after the wait: %d", code)
	}
	// A request with no Authorization header is never held up or counted.
	try("wrong")
	if rec := do(h, "GET", "/api/apps", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("anonymous read during the wait: %d", rec.Code)
	}
}

func TestConfigIDsCannotBePixletOptions(t *testing.T) {
	for id, want := range map[string]bool{
		"api_key": true, "station.id": true, "show-seconds": true, "_x": true, "A1": true, "$tz": true,
		"24hour": true, "1st": true, "2fa.enabled": true,
		"--output": false, "-o": false, "a b": false, "a=b": false, "": false, ".hidden": false, "$other": false,
	} {
		if got := validConfigID(id); got != want {
			t.Errorf("validConfigID(%q) = %v, want %v", id, got, want)
		}
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "evil", "evil.star"), "")
	writeFile(t, filepath.Join(dir, "evil", "config.json"), `[{"id":"--output","value":"/data/devices.json"}]`)
	s, err := NewServer(dir, fakeRenderer{})
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.modules {
		for _, a := range m.args {
			if strings.HasPrefix(a, "-") {
				t.Fatalf("a config id reached pixlet as an option: %q", a)
			}
		}
	}
}
