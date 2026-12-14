package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const testPassword = "correct horse battery staple"

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeRenderer "renders" a module to its own path, failing for any path in fail.
type fakeRenderer struct{ fail map[string]bool }

func (f fakeRenderer) Schema(_ context.Context, m Module) (json.RawMessage, error) {
	return json.RawMessage(`{"version":"1","schema":[]}`), nil
}

func (f fakeRenderer) Render(_ context.Context, m Module) ([]byte, error) {
	if f.fail[filepath.Base(m.StarFilePath)] {
		return nil, errors.New("boom")
	}
	return []byte(filepath.Base(m.StarFilePath)), nil
}

func newTestServer(t *testing.T, files []string, fail ...string) *Server {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "")
	}
	failSet := map[string]bool{}
	for _, f := range fail {
		failSet[f] = true
	}
	s, err := NewServer(dir, fakeRenderer{fail: failSet})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func execute(t *testing.T, h http.Handler) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/apps/execute", nil))
	return rec.Code, rec.Body.String()
}

func TestRotationSkipsAndRecordsFailures(t *testing.T) {
	s := newTestServer(t, []string{"a.star", "b.star", "c.star", "d.star"}, "b.star", "c.star")
	h := s.Routes(NewAuth(testPassword))

	var got []string
	for range 4 {
		code, body := execute(t, h)
		if code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		got = append(got, body)
	}
	if want := []string{"a.star", "d.star", "a.star", "d.star"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("rotation = %v, want %v", got, want)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/apps/failed", nil))
	var failed []FailedModule
	if err := json.Unmarshal(rec.Body.Bytes(), &failed); err != nil {
		t.Fatal(err)
	}
	// Signed out, the reason is withheld: it can hold an app's settings.
	if len(failed) != 2 || failed[0].Error != hiddenRenderError {
		t.Fatalf("failed = %+v", failed)
	}
}

func TestAllFailingReturnsNoContent(t *testing.T) {
	s := newTestServer(t, []string{"a.star", "b.star"}, "a.star", "b.star")
	if code, _ := execute(t, s.Routes(NewAuth(testPassword))); code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", code)
	}
}

func TestNoModulesReturnsNoContent(t *testing.T) {
	s := newTestServer(t, nil)
	if code, _ := execute(t, s.Routes(NewAuth(testPassword))); code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", code)
	}
}

func TestRescanRestoresFailedModules(t *testing.T) {
	s := newTestServer(t, []string{"a.star", "b.star"}, "a.star")
	h := s.Routes(NewAuth(testPassword))
	execute(t, h)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/rescan", nil)
	req.Header.Set("Authorization", "Bearer "+testPassword)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rescan status %d", rec.Code)
	}
	if len(s.modules) != 2 || len(s.failed) != 0 {
		t.Fatalf("after rescan: %d modules, %d failed", len(s.modules), len(s.failed))
	}
}

func TestAppsJSONShape(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "clock", "clock.star"), "")
	writeFile(t, filepath.Join(dir, "clock", "config.json"), `[{"id":"tz","value":"Europe/London"}]`)
	writeFile(t, filepath.Join(dir, "plain.star"), "")
	s, err := NewServer(dir, fakeRenderer{})
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/apps", nil)
	req.Header.Set("Authorization", "Bearer "+testPassword)
	s.Routes(NewAuth(testPassword)).ServeHTTP(rec, req)
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d apps", len(got))
	}
	if got[0]["config"] == nil || got[1]["config"] != nil {
		t.Fatalf("configs = %v, %v", got[0]["config"], got[1]["config"])
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content type %q", rec.Header().Get("Content-Type"))
	}
}

func TestConfigArgs(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{`[{"id":"tz","value":"UTC"},{"id":"n","value":3},{"id":"b","value":true}]`, []string{"tz=UTC", "n=3", "b=true"}},
		{`{"z":{"id":"tz","value":"UTC"},"a":{"id":"n","value":3}}`, []string{"n=3", "tz=UTC"}},
		{`[]`, []string{}},
	}
	for _, tt := range tests {
		got, err := configArgs([]byte(tt.in))
		if err != nil {
			t.Fatalf("%s: %v", tt.in, err)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("%s: got %v, want %v", tt.in, got, tt.want)
		}
	}
	for _, bad := range []string{`"x"`, `[{"value":1}]`, `{nope`} {
		if _, err := configArgs([]byte(bad)); err == nil {
			t.Fatalf("%s: expected error", bad)
		}
	}
}

func TestMissingModulesDir(t *testing.T) {
	if _, err := NewServer(filepath.Join(t.TempDir(), "nope"), fakeRenderer{}); err == nil {
		t.Fatal("expected error for missing dir")
	}
}

// TestPixletRenderer runs the real pixlet binary; skipped when it isn't installed.
func TestPixletRenderer(t *testing.T) {
	bin := os.Getenv("PIXLET_BIN")
	if bin == "" {
		bin = "pixlet"
	}
	if _, err := exec.LookPath(bin); err != nil {
		t.Skip("pixlet not installed")
	}

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "hello", "hello.star"), `
load("render.star", "render")
def main(config):
    return render.Root(child = render.Text(config.get("msg", "hi")))
`)
	writeFile(t, filepath.Join(dir, "hello", "config.json"), `[{"id":"msg","value":"yo"}]`)
	writeFile(t, filepath.Join(dir, "bad", "bad.star"), `def main(: nope`)

	s, err := NewServer(dir, PixletRenderer{Bin: bin, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.Routes(NewAuth(testPassword)).ServeHTTP(rec, httptest.NewRequest("GET", "/api/apps/execute", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("status %d, type %q, body %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if body := rec.Body.Bytes(); len(body) < 12 || string(body[:4]) != "RIFF" || string(body[8:12]) != "WEBP" {
		t.Fatalf("not a webp: %q", body)
	}
	if len(s.failed) != 1 || filepath.Base(s.failed[0].Module.StarFilePath) != "bad.star" {
		t.Fatalf("failed = %+v", s.failed)
	}
}

func TestRetryDelay(t *testing.T) {
	want := []time.Duration{5 * time.Minute, 15 * time.Minute, 45 * time.Minute, 135 * time.Minute, 6 * time.Hour, 6 * time.Hour}
	for i, w := range want {
		if got := retryDelay(i + 1); got != w {
			t.Errorf("retryDelay(%d) = %v, want %v", i+1, got, w)
		}
	}
}

func TestRetryFailed(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a.star", "flaky.star"} {
		writeFile(t, filepath.Join(dir, f), "")
	}
	fail := map[string]bool{"flaky.star": true}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s, err := NewServer(dir, fakeRenderer{fail: fail}, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for range 2 {
		s.RenderNext(ctx)
	}
	if len(s.failed) != 1 || s.failed[0].Attempts != 1 || !s.failed[0].NextRetry.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("failed = %+v", s.failed)
	}

	// Not due yet: nothing is tried.
	now = now.Add(4 * time.Minute)
	if n := s.RetryFailed(ctx); n != 0 || s.failed[0].Attempts != 1 {
		t.Fatalf("early retry: back %d, failed %+v", n, s.failed)
	}
	// Due, still failing: waits longer.
	now = now.Add(time.Minute)
	if n := s.RetryFailed(ctx); n != 0 || s.failed[0].Attempts != 2 || !s.failed[0].NextRetry.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("second try: back %d, failed %+v", n, s.failed)
	}
	// Fixed: back in the rotation.
	fail["flaky.star"] = false
	now = now.Add(15 * time.Minute)
	if n := s.RetryFailed(ctx); n != 1 || len(s.failed) != 0 || len(s.modules) != 2 {
		t.Fatalf("recovery: back %d, failed %+v, modules %d", n, s.failed, len(s.modules))
	}
	seen := map[string]bool{}
	for range 2 {
		m, _, err := s.RenderNext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		seen[filepath.Base(m.StarFilePath)] = true
	}
	if !seen["flaky.star"] || !seen["a.star"] {
		t.Fatalf("rotation after recovery = %v", seen)
	}
}

func TestExecuteRendersAreSpacedOut(t *testing.T) {
	s := newTestServer(t, []string{"a.star", "b.star"})
	s.executeGap = time.Hour
	h := s.Routes(NewAuth(testPassword))

	if _, body := execute(t, h); body != "a.star" {
		t.Fatalf("first = %q, want a.star", body)
	}
	// Asked again too soon: the same frame, and the rotation hasn't moved.
	for range 3 {
		if code, body := execute(t, h); code != http.StatusOK || body != "a.star" {
			t.Fatalf("too soon = %d %q, want 200 a.star", code, body)
		}
	}
	s.mu.Lock()
	s.executedAt = time.Now().Add(-2 * time.Hour)
	s.mu.Unlock()
	if _, body := execute(t, h); body != "b.star" {
		t.Fatalf("after the gap = %q, want b.star", body)
	}
}
