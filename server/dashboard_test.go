package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var bearer = map[string]string{"Authorization": "Bearer " + testPassword}

func storeServer(t *testing.T, files []string, fail ...string) (*Server, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		writeFile(t, filepath.Join(dir, f), "")
	}
	dataDir := t.TempDir()
	st, err := OpenStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	failSet := map[string]bool{}
	for _, f := range fail {
		failSet[f] = true
	}
	s, err := NewServer(dir, fakeRenderer{fail: failSet}, WithStore(st))
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Routes(NewAuth(testPassword)), dataDir
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestCurrentSkipAndShow(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})

	if rec := do(h, "GET", "/api/apps/current", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("current before any render: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/apps/skip", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous skip: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/apps/skip", "", bearer); rec.Code != http.StatusOK {
		t.Fatalf("skip: %d %s", rec.Code, rec.Body)
	}
	rec := do(h, "GET", "/api/apps/current", "", nil)
	if rec.Body.String() != "a.star" || rec.Header().Get("X-App-Id") != "local/a.star" {
		t.Fatalf("current = %q (%s)", rec.Body, rec.Header().Get("X-App-Id"))
	}
	// Reading current again must not advance the rotation.
	do(h, "GET", "/api/apps/current", "", nil)

	if rec := do(h, "POST", "/api/apps/show?id=local/c.star", "", bearer); rec.Code != http.StatusOK {
		t.Fatalf("show: %d %s", rec.Code, rec.Body)
	}
	st := decode[statusView](t, do(h, "GET", "/api/status", "", nil))
	if st.Current == nil || st.Current.ID != "local/c.star" || st.Next[0].ID != "local/a.star" || st.InRotation != 3 {
		t.Fatalf("status after show: %+v", st)
	}
	if _, body := execute(t, h); body != "a.star" {
		t.Fatalf("rotation after show continued with %q, want a.star", body)
	}
}

func TestPreviewDoesNotAdvance(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star", "b.star"})
	rec := do(h, "GET", "/api/apps/preview?id=local/b.star", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "b.star" {
		t.Fatalf("preview: %d %q", rec.Code, rec.Body)
	}
	if _, body := execute(t, h); body != "a.star" {
		t.Fatalf("execute after preview = %q, want a.star", body)
	}
	if rec := do(h, "GET", "/api/apps/preview?id=local/nope.star", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id: %d", rec.Code)
	}
}

func TestSaveConfigPersists(t *testing.T) {
	s, h, dataDir := storeServer(t, []string{"clock/clock.star"})
	cfg := `[{"id":"timezone","value":"Europe/London"},{"id":"24hour","value":true}]`
	if rec := do(h, "PUT", "/api/apps/config?id=local/clock/clock.star", cfg, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous save: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/apps/config?id=local/clock/clock.star", `{"broken":`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad config: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/apps/config?id=local/clock/clock.star", cfg, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if got := do(h, "GET", "/api/apps/config?id=local/clock/clock.star", "", bearer).Body.String(); got != cfg {
		t.Fatalf("config = %s", got)
	}
	if args := s.modules[0].args; len(args) != 2 || args[0] != "timezone=Europe/London" || args[1] != "24hour=true" {
		t.Fatalf("args = %v", args)
	}

	// A fresh server over the same data directory picks the saved config up.
	st, _ := OpenStore(dataDir)
	s2, err := NewServer(s.dir, fakeRenderer{}, WithStore(st))
	if err != nil {
		t.Fatal(err)
	}
	if string(s2.modules[0].Config) != cfg {
		t.Fatalf("after restart config = %s", s2.modules[0].Config)
	}
	if args := s2.modules[0].args; len(args) != 2 || args[1] != "24hour=true" {
		t.Fatalf("after restart args = %v", args)
	}
}

func upload(t *testing.T, h http.Handler, name, content string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("star", name)
	fw.Write([]byte(content))
	mw.Close()
	return do(h, "POST", "/api/uploads", buf.String(), map[string]string{
		"Authorization": "Bearer " + testPassword, "Content-Type": mw.FormDataContentType(),
	})
}

func TestUpload(t *testing.T) {
	_, h, dataDir := storeServer(t, nil, "broken.star")

	rec := upload(t, h, "../../My Clock.star", "x")
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	res := decode[map[string]string](t, rec)
	if !strings.HasPrefix(res["id"], "upload/my_clock-") || !strings.HasSuffix(res["id"], "/my_clock.star") {
		t.Fatalf("id = %q", res["id"])
	}
	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))
	if len(apps) != 1 || apps[0].ID != res["id"] || !apps[0].Removable {
		t.Fatalf("apps = %+v", apps)
	}

	// A file that doesn't render is refused and leaves nothing behind.
	if rec := upload(t, h, "broken.star", "x"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("broken upload: %d", rec.Code)
	}
	if rec := upload(t, h, "notes.txt", "x"); rec.Code != http.StatusBadRequest {
		t.Fatalf("non-star upload: %d", rec.Code)
	}
	entries, _ := os.ReadDir(filepath.Join(dataDir, uploadsDir))
	if len(entries) != 1 {
		t.Fatalf("uploads dir has %d entries, want 1", len(entries))
	}

	if rec := do(h, "DELETE", "/api/apps?id="+res["id"], "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil)); len(apps) != 0 {
		t.Fatalf("after remove: %+v", apps)
	}
}

func TestLocalAppsCannotBeRemoved(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star"})
	if rec := do(h, "DELETE", "/api/apps?id=local/a.star", "", bearer); rec.Code != http.StatusForbidden {
		t.Fatalf("remove local: %d", rec.Code)
	}
}

const testSHA = "0123456789abcdef0123456789abcdef01234567"

// fakeGitHub serves the API and raw-file endpoints the installer uses.
func fakeGitHub(t *testing.T, files map[string]string) *GitHub {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/repos/me/apps/commits/main", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, testSHA) })
	mux.HandleFunc("/api/repos/me/apps/git/trees/"+testSHA, func(w http.ResponseWriter, r *http.Request) {
		type entry struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Mode string `json:"mode"`
		}
		tree := []entry{{"apps/link/link.star", "blob", "120000"}} // a symlink: must be ignored
		for p := range files {
			tree = append(tree, entry{p, "blob", "100644"})
		}
		json.NewEncoder(w).Encode(map[string]any{"tree": tree})
	})
	mux.HandleFunc("/raw/me/apps/"+testSHA+"/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/raw/me/apps/"+testSHA+"/")
		if c, ok := files[p]; ok {
			fmt.Fprint(w, c)
			return
		}
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &GitHub{API: srv.URL + "/api", Raw: srv.URL + "/raw", Client: srv.Client()}
}

func TestInstallFromGitHub(t *testing.T) {
	dir, dataDir := t.TempDir(), t.TempDir()
	st, _ := OpenStore(dataDir)
	gh := fakeGitHub(t, map[string]string{
		"apps/bigclock/big_clock.star": "x",
		"apps/bigclock/manifest.yaml":  "name: Big Clock\nfileName: big_clock.star\n",
		"apps/bigclock/README.md":      "not copied",
		"apps/bigclock/big_clock.gif":  "GIF89a",
		"apps/broken/broken.star":      "x",
		"docs/readme.md":               "no app here",
	})
	s, err := NewServer(dir, fakeRenderer{fail: map[string]bool{"broken.star": true}}, WithStore(st), WithGitHub(gh))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes(NewAuth(testPassword))

	rec := do(h, "POST", "/api/sources/browse", `{"repo":"https://github.com/me/apps","ref":"main"}`, bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("browse: %d %s", rec.Code, rec.Body)
	}
	b := decode[struct {
		Commit string `json:"commit"`
		Apps   []struct {
			Dir   string `json:"dir"`
			Image string `json:"image"`
		} `json:"apps"`
	}](t, rec)
	if b.Commit != testSHA || len(b.Apps) != 2 || b.Apps[0].Dir != "apps/bigclock" || b.Apps[1].Dir != "apps/broken" || b.Apps[0].Image != "apps/bigclock/big_clock.gif" {
		t.Fatalf("browse = %+v", b)
	}

	mrec := do(h, "GET", "/api/sources/manifest?repo=me/apps&commit="+testSHA+"&dir=apps/bigclock", "", bearer)
	if mv := decode[manifestView](t, mrec); mv.Name != "Big Clock" {
		t.Fatalf("manifest = %d %s", mrec.Code, mrec.Body)
	}
	if rec := do(h, "GET", "/api/sources/manifest?repo=me/apps&commit="+testSHA+"&dir=apps/bigclock", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous manifest: %d", rec.Code)
	}

	src := decode[struct {
		Saved []SavedRepo `json:"saved"`
	}](t, do(h, "GET", "/api/sources", "", bearer))
	if len(src.Saved) != 1 || src.Saved[0].Owner != "me" || src.Saved[0].Ref != "main" {
		t.Fatalf("saved repos after browse = %+v", src.Saved)
	}
	if rec := do(h, "DELETE", "/api/sources/saved?repo=me/apps", "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body)
	}
	if saved, _ := st.SavedRepos(); len(saved) != 0 {
		t.Fatalf("after forget = %+v", saved)
	}

	body := `{"repo":"me/apps","ref":"main","commit":"` + testSHA + `","apps":["apps/bigclock","apps/broken","../../etc"]}`
	res := decode[struct {
		Results []installResult `json:"results"`
	}](t, do(h, "POST", "/api/sources/install", body, bearer))
	if len(res.Results) != 3 || !res.Results[0].OK || res.Results[1].OK || res.Results[2].OK {
		t.Fatalf("install results = %+v", res.Results)
	}
	for _, f := range []string{"README.md", "big_clock.gif"} {
		if _, err := os.Stat(filepath.Join(dataDir, githubDir, "me", "apps", "apps", "bigclock", f)); !os.IsNotExist(err) {
			t.Fatalf("%s was copied; only .star and manifest.yaml should be", f)
		}
	}

	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))
	if len(apps) != 1 || apps[0].ID != "github/me/apps/apps/bigclock/big_clock.star" || apps[0].Name != "Big Clock" || apps[0].Source != "github" {
		t.Fatalf("apps = %+v", apps)
	}
	if want := "https://github.com/me/apps/blob/" + testSHA + "/apps/bigclock/big_clock.star"; apps[0].CodeURL != want {
		t.Fatalf("code URL = %q, want %q", apps[0].CodeURL, want)
	}
	sources, _ := st.Sources()
	if len(sources) != 1 || sources[0].Commit != testSHA || len(sources[0].Apps) != 1 {
		t.Fatalf("sources = %+v", sources)
	}

	// Removing the last app from a source drops the source too.
	if rec := do(h, "DELETE", "/api/apps?id="+apps[0].ID, "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if sources, _ := st.Sources(); len(sources) != 0 {
		t.Fatalf("sources after remove = %+v", sources)
	}
}

func TestParseRepo(t *testing.T) {
	good := map[string]string{
		"https://github.com/verdantran/community":      "verdantran/community",
		"https://github.com/verdantran/community.git/": "verdantran/community",
		"verdantran/community":                         "verdantran/community",
	}
	for in, want := range good {
		o, r, err := ParseRepo(in)
		if err != nil || o+"/"+r != want {
			t.Errorf("ParseRepo(%q) = %s/%s, %v", in, o, r, err)
		}
	}
	for _, bad := range []string{
		"http://github.com/a/b", "https://evil.example/a/b", "https://user@github.com/a/b",
		"https://github.com/a/b/tree/main", "a/..", "../b", "a", "file:///etc/passwd", "https://github.com.evil.example/a/b",
	} {
		if _, _, err := ParseRepo(bad); err == nil {
			t.Errorf("ParseRepo(%q) accepted", bad)
		}
	}
	for _, d := range []string{"..", "apps/../x", "/abs", "a//b", ".hidden", "a/b c"} {
		if validAppDir(d) {
			t.Errorf("validAppDir(%q) accepted", d)
		}
	}
}

func TestManifestName(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "fuzzy", "fuzzy_clock.star"), "")
	writeFile(t, filepath.Join(dir, "fuzzy", "manifest.yaml"), "name: \"Fuzzy Clock\"\nfileName: fuzzy_clock.star\n")
	writeFile(t, filepath.Join(dir, "other", "big_clock.star"), "")
	mods, err := FindModules(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mods[0].Name != "Fuzzy Clock" || mods[1].Name != "Big Clock" {
		t.Fatalf("names = %q, %q", mods[0].Name, mods[1].Name)
	}
}

func TestPickImage(t *testing.T) {
	cases := []struct {
		dir   string
		files []string
		imgs  []string
		want  string
	}{
		{"apps/airquality", []string{"air_quality.star"}, []string{"air_quality.gif", "logo.png"}, "apps/airquality/air_quality.gif"},
		{"apps/x", []string{"x.star"}, []string{"a.png", "screenshot.png"}, "apps/x/screenshot.png"},
		{"apps/compactstocks", []string{"stocks.star"}, []string{"demo.jpg"}, "apps/compactstocks/demo.jpg"},
		{"apps/aflscores", []string{"afl.star"}, []string{"last_round.gif", "next_round.gif"}, ""},
		{"apps/countupclock", []string{"c.star"}, []string{"countupclock-2.png", "countupclock-1.png"}, "apps/countupclock/countupclock-1.png"},
		{"apps/none", []string{"none.star"}, nil, ""},
	}
	for _, c := range cases {
		if got := pickImage(c.dir, c.files, c.imgs); got != c.want {
			t.Errorf("pickImage(%s, %v) = %q, want %q", c.dir, c.imgs, got, c.want)
		}
	}
}

func TestParseManifest(t *testing.T) {
	m := parseManifest([]byte("---\nid: x\nname: \"Air Quality\"\nsummary: Monitor air\ndesc: >-\n  Monitor your local\n  air quality.\nauthor: Someone\nfileName: air_quality.star\n"))
	if m.name != "Air Quality" || m.summary != "Monitor air" || m.desc != "Monitor your local air quality." || m.author != "Someone" || m.fileName != "air_quality.star" {
		t.Fatalf("parseManifest = %+v", m)
	}
}

func TestInstallCopiesLoadedAssets(t *testing.T) {
	dir, dataDir := t.TempDir(), t.TempDir()
	st, _ := OpenStore(dataDir)
	gh := fakeGitHub(t, map[string]string{
		"apps/clock/clock.star": `load("render.star", "render")
load("images/hand@2x.png", HAND = "file")
load( "images/deep/tick.gif", TICK = "file")
load("helper.star", "helper")
load("../secret.json", S = "file")
load("/etc/passwd", P = "file")
`,
		"apps/clock/manifest.yaml":        "name: Clock\nfileName: clock.star\n",
		"apps/clock/helper.star":          "def helper(): pass",
		"apps/clock/images/hand@2x.png":   "PNG-hand",
		"apps/clock/images/deep/tick.gif": "GIF-tick",
		"apps/clock/images/unused.png":    "PNG-unused",
		"apps/clock/locales/en.json":      "{}",
		"apps/clock/clock.gif":            "screenshot",
		"apps/secret.json":                "outside the app",
		"apps/clock/images/notes.md":      "not data",
	})
	// helper.star has no main(), like a real helper module: rendering it
	// alone fails, so only the manifest's fileName may be test-rendered.
	s, err := NewServer(dir, fakeRenderer{fail: map[string]bool{"helper.star": true}}, WithStore(st), WithGitHub(gh))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes(NewAuth(testPassword))
	if rec := do(h, "POST", "/api/sources/browse", `{"repo":"me/apps","ref":"main"}`, bearer); rec.Code != http.StatusOK {
		t.Fatalf("browse: %d %s", rec.Code, rec.Body)
	}
	body := `{"repo":"me/apps","ref":"main","commit":"` + testSHA + `","apps":["apps/clock"]}`
	res := decode[struct {
		Results []installResult `json:"results"`
	}](t, do(h, "POST", "/api/sources/install", body, bearer))
	if len(res.Results) != 1 || !res.Results[0].OK {
		t.Fatalf("install = %+v", res.Results)
	}
	app := filepath.Join(dataDir, githubDir, "me", "apps", "apps", "clock")
	for f, want := range map[string]string{"images/hand@2x.png": "PNG-hand", "images/deep/tick.gif": "GIF-tick", "helper.star": "def helper(): pass"} {
		got, err := os.ReadFile(filepath.Join(app, filepath.FromSlash(f)))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", f, got, err)
		}
	}
	for _, f := range []string{"images/unused.png", "locales/en.json", "clock.gif", "images/notes.md", "../secret.json"} {
		if _, err := os.Stat(filepath.Join(app, filepath.FromSlash(f))); !os.IsNotExist(err) {
			t.Fatalf("%s was copied", f)
		}
	}
	// Only the app itself is in the rotation: not its helper, nor anything
	// under images/.
	if apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil)); len(apps) != 1 || apps[0].ID != "github/me/apps/apps/clock/clock.star" {
		t.Fatalf("apps = %+v", apps)
	}
}
