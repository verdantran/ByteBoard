package main

import (
	"net/http"
	"reflect"
	"testing"
)

func TestAnalyzeStar(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want appTraits
	}{
		{"offline clock", `
load("render.star", "render")
# Fonts from https://example.com/fonts (credit only)
def main():
    return render.Root(child = render.Text("12:00"))
`, appTraits{}},
		{"weather", `
"""Weather. Data from https://api.weather.gov (prose: not counted)."""
load("http.star", "http")
load("schema.star", "schema")
URL = "https://api.openweathermap.org/data/2.5/weather?q=%s"
# Old: "https://old.example.com"
def main(config):
    http.get(URL % config.get("city"))
    return render.Root(child = render.Marquee(child = render.Text("hi"), width = 64))
def get_schema():
    return schema.Schema(version = "1", fields = [
        schema.Location(id = "location", name = "Location", desc = "d", icon = "i"),
        schema.Text(id = "api_key", name = "API key", desc = "From the site", icon = "key"),
        schema.Toggle(id = "metric", name = "Metric", desc = "d", icon = "i", default = True),
    ])
def other_schema():
    return schema.Schema(version = "1", fields = [
        schema.Text(id = "city", name = "City", desc = "Town", icon = "i"),
    ])
`, appTraits{Network: true, Hosts: []string{"api.openweathermap.org"}, Settings: 4, Location: true, Account: true, Animated: true}},
		{"sender", `
load("http.star", "http")
load("secret.star", "secret")
def main():
    http.post("https://hooks.example.com/x#frag", json_body = {"a": "#not a comment"})
`, appTraits{Network: true, Hosts: []string{"hooks.example.com"}, Sends: true, Secret: true}},
		{"key named by its label", `
load("schema.star", "schema")
f = [schema.Text(id = "v3", name = "API Key (One Call)", desc = "d", icon = "i"), schema.Text(id = "city", name = "City", desc = "d", icon = "i")]
`, appTraits{Settings: 2, Account: true}},
		{"plain text field", `
load("schema.star", "schema")
f = [schema.Text(id = "city", name = "City", desc = "Your town", icon = "i"), schema.Text(id = "author", name = "Author", desc = "d", icon = "i")]
`, appTraits{Settings: 2}},
		{"oauth, no network", `
load("schema.star", "schema")
s = schema.OAuth2(id = "auth", name = "Account")
x = "https://example.com"
`, appTraits{Settings: 1, Account: true}},
	}
	for _, c := range cases {
		if got := analyzeStar([]byte(c.src)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestRepoTraits(t *testing.T) {
	dir, dataDir := t.TempDir(), t.TempDir()
	st, _ := OpenStore(dataDir)
	gh := fakeGitHub(t, map[string]string{
		"apps/news/news.star":   `load("http.star", "http")` + "\n" + `F = "https://feeds.example.com/rss"`,
		"apps/news/helper.star": `load("animation.star", "animation")`,
	})
	s, err := NewServer(dir, fakeRenderer{}, WithStore(st), WithGitHub(gh))
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes(NewAuth(testPassword))
	if rec := do(h, "GET", "/api/sources/traits?repo=me/apps&commit="+testSHA+"&dir=apps/news", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	rec := do(h, "GET", "/api/sources/traits?repo=me/apps&commit="+testSHA+"&dir=apps/news", "", bearer)
	if got := decode[appTraits](t, rec); !got.Network || !got.Animated || !reflect.DeepEqual(got.Hosts, []string{"feeds.example.com"}) {
		t.Fatalf("traits = %d %+v", rec.Code, got)
	}
	if rec := do(h, "GET", "/api/sources/traits?repo=me/apps&commit="+testSHA+"&dir=apps/none", "", bearer); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown app: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/sources/traits?repo=me/apps&commit="+testSHA+"&dir=../x", "", bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad dir: %d", rec.Code)
	}
}
