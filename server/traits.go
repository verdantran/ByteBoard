package main

import (
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Traits describe what an app does, read from its Starlark source as text
// before it's installed: whether it uses the internet and which sites, whether
// it sends data, what it needs setting up. Reading the source runs none of
// it. It's a guide, not a guarantee: code can build addresses at run time.
type appTraits struct {
	Network  bool     `json:"network"`            // loads http.star
	Hosts    []string `json:"hosts,omitempty"`    // sites named in its code
	Sends    bool     `json:"sends,omitempty"`    // POST, PUT, PATCH or DELETE
	Settings int      `json:"settings,omitempty"` // fields in its schema
	Location bool     `json:"location,omitempty"` // asks for a location
	Account  bool     `json:"account,omitempty"`  // asks for a key, token or sign-in
	Secret   bool     `json:"secret,omitempty"`   // decrypts a key bundled for another service
	Animated bool     `json:"animated,omitempty"`
}

const (
	maxTraitHosts = 12
	maxTraitCache = 4000
)

var (
	traitLoadRe     = regexp.MustCompile(`\bload\(\s*"([^"]{1,300})"`)
	traitSendRe     = regexp.MustCompile(`\bhttp\.(post|put|patch|delete)\(`)
	traitFieldRe    = regexp.MustCompile(`\bschema\.(Text|Toggle|Dropdown|Location|LocationBased|Color|Typeahead|DateTime|PhotoSelect|OAuth2|Generated|Notification)\(`)
	traitLocationRe = regexp.MustCompile(`\bschema\.(Location|LocationBased)\(`)
	traitOAuthRe    = regexp.MustCompile(`\bschema\.OAuth2\(`)
	// A text field whose id or name is a key, token or password.
	traitTextFieldRe = regexp.MustCompile(`\bschema\.Text\(`)
	traitFieldAttrRe = regexp.MustCompile(`\b(?:id|name)\s*=\s*"([^"]{1,100})"`)
	traitKeyIDRe     = regexp.MustCompile(`(?i)\bapi|key|token|secret|password|passwd|auth(?:$|[^o])`)
	traitAnimRe      = regexp.MustCompile(`\brender\.(Animation|Marquee)\(`)
	// An address that starts a string, as code uses one; not prose mentions.
	traitURLRe = regexp.MustCompile(`"(https?://[^"\s]{1,300})`)
)

// analyzeStar reads the traits of an app from the source of its .star files.
func analyzeStar(sources ...[]byte) appTraits {
	var t appTraits
	hosts := map[string]bool{}
	for _, src := range sources {
		code := stripComments(string(src))
		for _, m := range traitLoadRe.FindAllStringSubmatch(code, -1) {
			switch m[1] {
			case "http.star":
				t.Network = true
			case "secret.star":
				t.Secret = true
			case "animation.star":
				t.Animated = true
			}
		}
		t.Sends = t.Sends || traitSendRe.MatchString(code)
		t.Settings += len(traitFieldRe.FindAllString(code, -1))
		t.Location = t.Location || traitLocationRe.MatchString(code)
		t.Account = t.Account || traitOAuthRe.MatchString(code)
		for _, loc := range traitTextFieldRe.FindAllStringIndex(code, -1) {
			// The field's arguments: up to the next field, at most 600 bytes.
			args := code[loc[1]:min(len(code), loc[1]+600)]
			if next := strings.Index(args, "schema."); next >= 0 {
				args = args[:next]
			}
			for _, m := range traitFieldAttrRe.FindAllStringSubmatch(args, -1) {
				if traitKeyIDRe.MatchString(m[1]) {
					t.Account = true
				}
			}
		}
		t.Animated = t.Animated || traitAnimRe.MatchString(code)
		for _, m := range traitURLRe.FindAllStringSubmatch(code, -1) {
			if u, err := url.Parse(m[1]); err == nil && u.Hostname() != "" && !strings.Contains(u.Hostname(), "{") {
				hosts[strings.ToLower(u.Hostname())] = true
			}
		}
	}
	// Sites only count when the app can reach them; otherwise they're credits.
	if t.Network {
		t.Hosts = slices.Sorted(func(yield func(string) bool) {
			for h := range hosts {
				if !yield(h) {
					return
				}
			}
		})
		if len(t.Hosts) > maxTraitHosts {
			t.Hosts = t.Hosts[:maxTraitHosts]
		}
	}
	t.Sends = t.Sends && t.Network
	return t
}

// stripComments drops Starlark "#" comments, keeping strings intact, so
// addresses and code in comments aren't counted.
func stripComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	var quote byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == '\\' && i+1 < len(src) {
				b.WriteByte(c)
				i++
				c = src[i]
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				b.WriteByte('\n')
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// handleRepoTraits describes what an app does before it's installed, from
// its .star files read as text.
func (s *Server) handleRepoTraits(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	q := r.URL.Query()
	owner, repo, err := ParseRepo(q.Get("repo"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sha, dir := q.Get("commit"), q.Get("dir")
	if !shaRe.MatchString(sha) || !validAppDir(dir) {
		http.Error(w, "Invalid commit or app folder.", http.StatusBadRequest)
		return
	}
	key := owner + "/" + repo + "@" + sha + ":" + dir
	s.mu.Lock()
	t, ok := s.traits[key]
	s.mu.Unlock()
	if !ok {
		// Only read apps the listing knows about.
		apps, _, err := s.listApps(r.Context(), owner, repo, sha)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		i := slices.IndexFunc(apps, func(a RepoApp) bool { return a.Dir == dir })
		if i < 0 {
			http.Error(w, "App not found in that repository.", http.StatusNotFound)
			return
		}
		var sources [][]byte
		for _, f := range apps[i].Files {
			if path.Ext(f) != ".star" {
				continue
			}
			data, err := s.github.Fetch(r.Context(), owner, repo, sha, dir+"/"+f)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			sources = append(sources, data)
		}
		t = analyzeStar(sources...)
		s.mu.Lock()
		if len(s.traits) >= maxTraitCache {
			s.traits = map[string]appTraits{}
		}
		s.traits[key] = t
		s.mu.Unlock()
	}
	w.Header().Set("Cache-Control", "private, max-age=86400") // pinned to a commit
	writeJSON(w, t)
}
