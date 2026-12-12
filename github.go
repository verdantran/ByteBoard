package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	maxTreeBytes    = 32 << 20
	maxAppFileBytes = 512 << 10
	maxAppFiles     = 20

	// Data files an app loads at run time (images, translations), copied
	// with it when it's installed. Only files its code loads are fetched.
	maxAppAssets     = 300
	maxAppAssetBytes = 16 << 20 // all of one app's assets together
	maxAssetDirDepth = 3        // images/hands/1.png is 2 below the app
)

var (
	ownerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	repoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	refRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
	shaRe   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// Path segments of app directories and files: no "..", no odd characters.
	// "@" is allowed after the first character for names like closed@2x.png.
	segmentRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._@-]{0,99}$`)
)

// GitHub fetches apps from public repositories. It only ever talks to the
// two fixed hosts below, so a repository "URL" from the dashboard can't be
// used to make the server reach anywhere else.
type GitHub struct {
	API    string // https://api.github.com
	Raw    string // https://raw.githubusercontent.com
	Token  string // optional, raises the API rate limit
	Client *http.Client
}

func NewGitHub(token string) *GitHub {
	return &GitHub{
		API:    "https://api.github.com",
		Raw:    "https://raw.githubusercontent.com",
		Token:  token,
		Client: &http.Client{Timeout: 30 * time.Second},
	}
}

// ParseRepo accepts "owner/repo" or a github.com URL.
func ParseRepo(s string) (owner, repo string, err error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || (u.Host != "github.com" && u.Host != "www.github.com") || u.User != nil {
			return "", "", errors.New("Only https://github.com repositories are supported.")
		}
		s = u.Path
	}
	s = strings.TrimSuffix(strings.Trim(s, "/"), ".git")
	parts := strings.Split(s, "/")
	if len(parts) != 2 || !ownerRe.MatchString(parts[0]) || !repoRe.MatchString(parts[1]) || parts[1] == "." || parts[1] == ".." {
		return "", "", errors.New("Enter a GitHub repository like https://github.com/owner/repo.")
	}
	return parts[0], parts[1], nil
}

func validRef(ref string) bool {
	return refRe.MatchString(ref) && !strings.Contains(ref, "..")
}

// validAppDir checks a repository-relative directory: plain segments only.
func validAppDir(dir string) bool {
	if dir == "" || len(dir) > 300 {
		return false
	}
	for _, seg := range strings.Split(dir, "/") {
		if !segmentRe.MatchString(seg) || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func (g *GitHub) get(ctx context.Context, u, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "matrix-api")
	if g.Token != "" && strings.HasPrefix(u, g.API) {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("contacting GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("Repository or branch not found on GitHub. Check that it's public and the branch name is right.")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("GitHub rate limit reached. Try again later or set GITHUB_TOKEN on the server.")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response from GitHub is larger than %d bytes", limit)
	}
	return data, nil
}

// Resolve turns a branch or tag into the commit it points at, so everything
// installed is pinned to an exact commit.
func (g *GitHub) Resolve(ctx context.Context, owner, repo, ref string) (string, error) {
	if !validRef(ref) {
		return "", errors.New("Invalid branch or tag name.")
	}
	u := fmt.Sprintf("%s/repos/%s/%s/commits/%s", g.API, owner, repo, url.PathEscape(ref))
	body, err := g.get(ctx, u, "application/vnd.github.sha", 1<<10)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(body))
	if !shaRe.MatchString(sha) {
		return "", errors.New("Unexpected response from GitHub while looking up that branch.")
	}
	return sha, nil
}

// RepoApp is a directory in the repository that holds at least one .star file.
type RepoApp struct {
	Dir   string   `json:"dir"`
	Name  string   `json:"name"`
	Files []string `json:"-"`
	// Assets are data files under the app's directory (paths relative to
	// it), which its code may load. Only the ones it does load are copied.
	Assets map[string]int64 `json:"-"`
	// Image is a screenshot the repository ships for the app (a path in the
	// repository), if one can be picked out. Showing it runs no app code.
	Image string `json:"image,omitempty"`
}

// ListApps lists every directory with .star files at a commit. Only the
// files directly in that directory belong to the app.
func (g *GitHub) ListApps(ctx context.Context, owner, repo, sha string) ([]RepoApp, bool, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/git/trees/%s?recursive=1", g.API, owner, repo, sha)
	body, err := g.get(ctx, u, "application/vnd.github+json", maxTreeBytes)
	if err != nil {
		return nil, false, err
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Mode string `json:"mode"`
			Size int64  `json:"size"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := json.Unmarshal(body, &tree); err != nil {
		return nil, false, fmt.Errorf("reading repository listing: %w", err)
	}

	files := map[string][]string{}
	images := map[string][]string{}
	hasStar := map[string]bool{}
	type blob struct {
		path string
		size int64
	}
	var data []blob // candidate assets, assigned to apps below
	for _, e := range tree.Tree {
		// Plain files only (mode 100644/100755): no symlinks or submodules.
		if e.Type != "blob" || (e.Mode != "100644" && e.Mode != "100755") || e.Size > maxAppFileBytes {
			continue
		}
		dir, file := path.Split(e.Path)
		dir = strings.TrimSuffix(dir, "/")
		if !validAppDir(dir) || !segmentRe.MatchString(file) {
			continue
		}
		if isAssetFile(file) {
			data = append(data, blob{e.Path, e.Size})
		}
		if isPreviewImage(file) && e.Size <= maxPreviewImageBytes {
			images[dir] = append(images[dir], file)
			continue
		}
		if !wantedAppFile(file) {
			continue
		}
		files[dir] = append(files[dir], file)
		if path.Ext(file) == ".star" {
			hasStar[dir] = true
		}
	}

	// A data file belongs to the nearest app directory above it.
	assets := map[string]map[string]int64{}
	for _, b := range data {
		d := path.Dir(b.path)
		for depth := 0; depth <= maxAssetDirDepth && d != "."; depth++ {
			if hasStar[d] {
				if assets[d] == nil {
					assets[d] = map[string]int64{}
				}
				assets[d][strings.TrimPrefix(b.path, d+"/")] = b.size
				break
			}
			d = path.Dir(d)
		}
	}

	var apps []RepoApp
	for dir := range hasStar {
		if len(files[dir]) > maxAppFiles {
			continue
		}
		apps = append(apps, RepoApp{Dir: dir, Name: titleCase(path.Base(dir)), Files: files[dir], Assets: assets[dir], Image: pickImage(dir, files[dir], images[dir])})
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].Dir < apps[j].Dir })
	return apps, tree.Truncated, nil
}

// isAssetFile is a data file an app may load: images, translations and the
// like. Never Starlark: a .star file in a subdirectory would be taken for an
// app of its own.
func isAssetFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".gif", ".webp", ".jpg", ".jpeg", ".bmp", ".svg",
		".json", ".yaml", ".yml", ".txt", ".csv":
		return name != "manifest.yaml"
	}
	return false
}

// wantedAppFile is what we copy from an app directory: its Starlark and the
// manifest that names it. Data files it loads are copied separately.
func wantedAppFile(name string) bool {
	return path.Ext(name) == ".star" || name == "manifest.yaml"
}

// maxPreviewImageBytes caps screenshots the dashboard will load from GitHub.
const maxPreviewImageBytes = 4 << 20

func isPreviewImage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".gif", ".webp", ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

// pickImage chooses the image that most likely shows the app: one named
// screenshot, then one named after the app or its .star file, then the only
// image there is. Apps with several unrelated images get none.
func pickImage(dir string, files, imgs []string) string {
	if len(imgs) == 0 {
		return ""
	}
	sort.Strings(imgs)
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSuffix(s, path.Ext(s)))
		return strings.NewReplacer("_", "", "-", "", " ", "").Replace(s)
	}
	names := map[string]bool{norm(path.Base(dir)): true}
	for _, f := range files {
		if path.Ext(f) == ".star" {
			names[norm(f)] = true
		}
	}
	pick := func(match func(string) bool) string {
		for _, img := range imgs {
			if match(norm(img)) {
				return dir + "/" + img
			}
		}
		return ""
	}
	if p := pick(func(n string) bool { return strings.HasPrefix(n, "screenshot") }); p != "" {
		return p
	}
	if p := pick(func(n string) bool { return names[n] }); p != "" {
		return p
	}
	if len(imgs) == 1 {
		return dir + "/" + imgs[0]
	}
	return pick(func(n string) bool {
		for name := range names {
			if strings.HasPrefix(n, name) {
				return true
			}
		}
		return false
	})
}

// Fetch downloads one file of a commit.
func (g *GitHub) Fetch(ctx context.Context, owner, repo, sha, file string) ([]byte, error) {
	if !shaRe.MatchString(sha) {
		return nil, errors.New("invalid commit")
	}
	u := fmt.Sprintf("%s/%s/%s/%s/%s", g.Raw, owner, repo, sha, file)
	return g.get(ctx, u, "", maxAppFileBytes)
}
