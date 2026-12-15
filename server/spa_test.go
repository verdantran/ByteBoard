package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDashboardServesPagesAndRedirectsOldAddresses(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<title>ByteBoard</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc.js"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := dashboardHeaders(dashboard(dir))
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec
	}

	for _, page := range []string{"/", "/library", "/app?id=local/x/x.star", "/add", "/settings", "/react", "/login?next=%2Fadd"} {
		rec := get(page)
		if rec.Code != http.StatusOK || rec.Body.String() != "<title>ByteBoard</title>" {
			t.Errorf("GET %s = %d %q, want the dashboard page", page, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s has no Content-Security-Policy", page)
		}
	}

	redirects := map[string]string{
		"/index.html":                  "/",
		"/add.html":                    "/add",
		"/app.html?id=local/x/x.star":  "/app?id=local/x/x.star",
		"/login.html?next=%2Fadd.html": "/login?next=%2Fadd.html",
	}
	for from, to := range redirects {
		rec := get(from)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != to {
			t.Errorf("GET %s = %d to %q, want a redirect to %q", from, rec.Code, rec.Header().Get("Location"), to)
		}
	}

	if rec := get("/assets/index-abc.js"); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") == "no-cache" {
		t.Errorf("GET a built asset = %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	for _, missing := range []string{"/routines", "/routines.html", "/nope"} {
		if rec := get(missing); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", missing, rec.Code)
		}
	}
}
