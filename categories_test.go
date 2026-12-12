package main

import (
	"net/http"
	"os"
	"testing"
)

func TestCategorize(t *testing.T) {
	for _, c := range []struct{ name, summary, desc, want string }{
		{"Tube Status", "Current status from TfL", "", "transport"},
		{"National Rail", "Live UK train departures", "", "transport"},
		{"Planetarium", "Shows where the planets are", "", "news"}, // not "plane"
		{"MS Teams Status", "Show your MS Teams status", "", "productivity"},
		{"NFL Scores", "NFL football scores", "", "sports"},
		{"Package Tracker", "Track packages", "", "productivity"}, // not "pac-man"
		{"Fuzzy Clock", "Shows the time in words", "", "clocks"},
		{"Air Quality", "Local AQI", "", "weather"},
		{"Bitcoin Ticker", "BTC price", "", "finance"},
		{"Kopp's Custard", "Today's Kopp's flavors", "", "other"},
		// The description counts, but less than the name and summary.
		{"Pixel Pal", "A tiny friend", "Shows today's weather forecast and temperature.", "weather"},
		{"Stonks", "Stock prices", "Also shows the weather.", "finance"},
	} {
		if got := categorize(c.name, c.summary, c.desc); got != c.want {
			t.Errorf("categorize(%q, %q) = %s, want %s", c.name, c.summary, got, c.want)
		}
	}
}

func TestRepoCatalog(t *testing.T) {
	dir, dataDir := t.TempDir(), t.TempDir()
	st, _ := OpenStore(dataDir)
	gh := fakeGitHub(t, map[string]string{
		"apps/tube/tube.star":          "x",
		"apps/tube/manifest.yaml":      "name: Tube Status\nsummary: Current status from TfL\nauthor: someone\n",
		"apps/nfl/nfl.star":            "x",
		"apps/nfl/manifest.yaml":       "name: NFL Scores\nsummary: NFL football scores\n",
		"apps/bigclock/big_clock.star": "x", // no manifest: guessed from the folder name
	})
	s, err := NewServer(dir, fakeRenderer{}, WithStore(st), WithGitHub(gh))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes(NewAuth(testPassword))
	url := "/api/sources/catalog?repo=me/apps&commit=" + testSHA

	if rec := do(h, "GET", url, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous catalog: %d", rec.Code)
	}
	rec := do(h, "GET", url, "", bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog: %d %s", rec.Code, rec.Body)
	}
	v := decode[catalogView](t, rec)
	if e := v.Apps["apps/tube"]; e.Category != "transport" || e.Name != "Tube Status" || e.Author != "someone" {
		t.Errorf("tube = %+v", e)
	}
	if e := v.Apps["apps/nfl"]; e.Category != "sports" {
		t.Errorf("nfl = %+v", e)
	}
	if e := v.Apps["apps/bigclock"]; e.Category != "clocks" {
		t.Errorf("bigclock = %+v", e)
	}
	if len(v.Categories) != len(categories)+1 || v.Categories[len(v.Categories)-1].ID != otherCategory {
		t.Errorf("categories = %+v", v.Categories)
	}

	// Kept on disk: a new server reads it without asking GitHub.
	if _, err := os.Stat(dataDir + "/catalogs/" + testSHA + ".json"); err != nil {
		t.Fatalf("catalog not saved: %v", err)
	}
	s2, _ := NewServer(dir, fakeRenderer{}, WithStore(st), WithGitHub(&GitHub{API: "http://127.0.0.1:1", Raw: "http://127.0.0.1:1"}))
	apps, err := s2.buildCatalog(t.Context(), "me", "apps", testSHA)
	if err != nil || apps["apps/tube"].Category != "transport" {
		t.Fatalf("from disk: %v %+v", err, apps)
	}

	if rec := do(h, "GET", "/api/sources/catalog?repo=me/apps&commit=nope", "", bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad commit: %d", rec.Code)
	}
}
