package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime/multipart"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxUploadBytes   = 256 << 10
	maxInstallPerReq = 50
	maxRepoPreviews  = 300
)

var errInstallUnavailable = errors.New("Adding apps requires a writable data folder (DATA_DIR).")

func (s *Server) requireStore(w http.ResponseWriter) bool {
	if s.store == nil || s.github == nil {
		http.Error(w, errInstallUnavailable.Error(), http.StatusServiceUnavailable)
		return false
	}
	return true
}

func readJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		http.Error(w, "Invalid JSON body.", http.StatusBadRequest)
		return false
	}
	return true
}

// installedDir is where an app directory from a repository lives in the store.
func installedDir(owner, repo, dir string) string {
	return filepath.Join(githubDir, owner, repo, filepath.FromSlash(dir))
}

// --- browsing

type browseApp struct {
	RepoApp
	Installed bool `json:"installed"`
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var req struct {
		Repo string `json:"repo"`
		Ref  string `json:"ref"`
	}
	if !readJSONBody(w, r, &req) {
		return
	}
	owner, repo, err := ParseRepo(req.Repo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Ref == "" {
		req.Ref = "main"
	}
	sha, err := s.github.Resolve(r.Context(), owner, repo, req.Ref)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	apps, truncated, err := s.listApps(r.Context(), owner, repo, sha)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	installed := map[string]bool{}
	if sources, err := s.store.Sources(); err == nil {
		for _, src := range sources {
			if src.Owner == owner && src.Repo == repo {
				for _, d := range src.Apps {
					installed[d] = true
				}
			}
		}
	}
	out := make([]browseApp, len(apps))
	for i, a := range apps {
		out[i] = browseApp{RepoApp: a, Installed: installed[a.Dir]}
	}
	if err := s.store.SaveRepo(SavedRepo{Owner: owner, Repo: repo, Ref: req.Ref, UsedAt: time.Now().UTC()}); err != nil {
		slog.Error("saving repository", "err", err) // browsing still worked
	}
	writeJSON(w, map[string]any{
		"owner": owner, "repo": repo, "ref": req.Ref, "commit": sha,
		"apps": out, "truncated": truncated,
	})
}

type treeListing struct {
	apps      []RepoApp
	truncated bool
}

// listApps lists a repository's apps at a commit. A commit's tree never
// changes, so listings are cached: the community repository's is several MB
// and each fetch counts against GitHub's rate limit.
func (s *Server) listApps(ctx context.Context, owner, repo, sha string) ([]RepoApp, bool, error) {
	key := owner + "/" + repo + "@" + sha
	s.mu.Lock()
	l, ok := s.trees[key]
	s.mu.Unlock()
	if ok {
		return l.apps, l.truncated, nil
	}
	apps, truncated, err := s.github.ListApps(ctx, owner, repo, sha)
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	if len(s.trees) >= 8 {
		s.trees = map[string]treeListing{}
	}
	s.trees[key] = treeListing{apps, truncated}
	s.mu.Unlock()
	return apps, truncated, nil
}

// fetchApp downloads an app directory at a commit into a staging directory
// and test-renders it. It returns the staged path (store-relative) and a
// cleanup function; the caller moves the staged directory into place.
func (s *Server) fetchApp(ctx context.Context, owner, repo, sha, dir string) (staged string, preview []byte, cleanup func(), err error) {
	if !validAppDir(dir) {
		return "", nil, nil, errors.New("Invalid app folder.")
	}
	apps, _, err := s.listApps(ctx, owner, repo, sha)
	if err != nil {
		return "", nil, nil, err
	}
	i := slices.IndexFunc(apps, func(a RepoApp) bool { return a.Dir == dir })
	if i < 0 {
		return "", nil, nil, fmt.Errorf("no app found at %s in %s", dir, owner+"/"+repo)
	}
	return s.stageFiles(ctx, apps[i], func(file string) ([]byte, error) {
		return s.github.Fetch(ctx, owner, repo, sha, dir+"/"+file)
	})
}

func (s *Server) stageFiles(ctx context.Context, app RepoApp, get func(file string) ([]byte, error)) (string, []byte, func(), error) {
	staged, cleanup, err := s.store.Staging()
	if err != nil {
		return "", nil, nil, err
	}
	var stars []string
	for _, f := range app.Files {
		data, err := get(f)
		if err != nil {
			cleanup()
			return "", nil, nil, fmt.Errorf("downloading %s: %w", f, err)
		}
		if err := s.store.WriteFile(filepath.Join(staged, f), data); err != nil {
			cleanup()
			return "", nil, nil, err
		}
		if path.Ext(f) == ".star" {
			stars = append(stars, f)
		}
	}
	if err := s.stageAssets(app, staged, stars, get); err != nil {
		cleanup()
		return "", nil, nil, err
	}
	// The app must render before it's accepted: its main file, if the
	// manifest names one that's here (the others are helpers it loads),
	// otherwise every .star file.
	if man, err := s.store.ReadFile(filepath.Join(staged, "manifest.yaml")); err == nil {
		if entry := parseManifest(man).fileName; slices.Contains(stars, entry) {
			stars = []string{entry}
		}
	}
	var first []byte
	for _, f := range stars {
		img, err := s.testRender(ctx, s.store.Abs(filepath.Join(staged, f)))
		if err != nil {
			cleanup()
			return "", nil, nil, fmt.Errorf("%s failed to render: %w", f, err)
		}
		if first == nil {
			first = img
		}
	}
	return staged, first, cleanup, nil
}

// loadRe finds the files a Starlark program loads: load("images/a.png", ...).
var loadRe = regexp.MustCompile(`\bload\(\s*"([^"]{1,300})"`)

// stageAssets copies the data files the app's code loads (and that the
// repository has under its directory) into staged, next to the code.
func (s *Server) stageAssets(app RepoApp, staged string, stars []string, get func(string) ([]byte, error)) error {
	if len(app.Assets) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, f := range stars {
		src, err := s.store.ReadFile(filepath.Join(staged, f))
		if err != nil {
			return err
		}
		for _, m := range loadRe.FindAllStringSubmatch(string(src), -1) {
			p := path.Clean(m[1])
			if _, ok := app.Assets[p]; ok && filepath.IsLocal(p) && validAppDir(p) {
				want[p] = true
			}
		}
	}
	if len(want) > maxAppAssets {
		return fmt.Errorf("this app loads %d files (limit is %d)", len(want), maxAppAssets)
	}
	var total int64
	for p := range want {
		total += app.Assets[p]
	}
	if total > maxAppAssetBytes {
		return fmt.Errorf("this app's files total %d MB (limit is %d MB)", total>>20, maxAppAssetBytes>>20)
	}
	for _, p := range slices.Sorted(maps.Keys(want)) {
		data, err := get(p)
		if err != nil {
			return fmt.Errorf("downloading %s: %w", p, err)
		}
		if err := s.store.WriteFile(filepath.Join(staged, filepath.FromSlash(p)), data); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) testRender(ctx context.Context, file string) ([]byte, error) {
	select {
	case s.previewSem <- struct{}{}:
		defer func() { <-s.previewSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.renderer.Render(ctx, Module{ID: "staging", StarFilePath: file})
}

type manifestView struct {
	Name    string `json:"name,omitempty"`
	Summary string `json:"summary,omitempty"`
	Desc    string `json:"desc,omitempty"`
	Author  string `json:"author,omitempty"`
}

const maxManifestCache = 2000

// handleRepoManifest describes an app before it is installed, from its
// manifest.yaml: text only, so reading it runs none of the app's code.
func (s *Server) handleRepoManifest(w http.ResponseWriter, r *http.Request) {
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
	v, ok := s.manifests[key]
	s.mu.Unlock()
	if !ok {
		// Only fetch manifests the listing knows about.
		apps, _, err := s.listApps(r.Context(), owner, repo, sha)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		i := slices.IndexFunc(apps, func(a RepoApp) bool { return a.Dir == dir })
		if i < 0 || !slices.Contains(apps[i].Files, "manifest.yaml") {
			writeJSON(w, manifestView{})
			return
		}
		data, err := s.github.Fetch(r.Context(), owner, repo, sha, dir+"/manifest.yaml")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		m := parseManifest(data)
		v = manifestView{Name: m.name, Summary: clip(m.summary, 200), Desc: clip(m.desc, 600), Author: clip(m.author, 100)}
		s.mu.Lock()
		if len(s.manifests) >= maxManifestCache {
			s.manifests = map[string]manifestView{}
		}
		s.manifests[key] = v
		s.mu.Unlock()
	}
	w.Header().Set("Cache-Control", "private, max-age=86400") // pinned to a commit, so it never changes
	writeJSON(w, v)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// handleRepoPreview renders an app from a repository before it is installed,
// for the tiles in the Add apps screen. Previews are cached per commit.
func (s *Server) handleRepoPreview(w http.ResponseWriter, r *http.Request) {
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
	c, ok := s.repoPrev[key]
	s.mu.Unlock()
	if !ok {
		_, img, cleanup, err := s.fetchApp(r.Context(), owner, repo, sha, dir)
		if err != nil {
			if r.Context().Err() == nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			}
			return
		}
		cleanup()
		c = cachedImage{img: img, at: time.Now()}
		s.mu.Lock()
		if len(s.repoPrev) >= maxRepoPreviews {
			s.repoPrev = map[string]cachedImage{}
		}
		s.repoPrev[key] = c
		s.mu.Unlock()
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "private, max-age=86400") // a commit's render doesn't change much
	w.Write(c.img)
}

// --- installing and updating

type installResult struct {
	Dir   string `json:"dir"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var req struct {
		Repo   string   `json:"repo"`
		Ref    string   `json:"ref"`
		Commit string   `json:"commit"`
		Apps   []string `json:"apps"`
	}
	if !readJSONBody(w, r, &req) {
		return
	}
	owner, repo, err := ParseRepo(req.Repo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !shaRe.MatchString(req.Commit) || !validRef(req.Ref) || len(req.Apps) == 0 || len(req.Apps) > maxInstallPerReq {
		http.Error(w, fmt.Sprintf("Provide a commit, a branch, and between 1 and %d apps.", maxInstallPerReq), http.StatusBadRequest)
		return
	}

	s.installMu.Lock()
	defer s.installMu.Unlock()
	results := s.installApps(r.Context(), owner, repo, req.Commit, req.Apps)

	var ok []string
	for _, res := range results {
		if res.OK {
			ok = append(ok, res.Dir)
		}
	}
	if len(ok) > 0 {
		err := s.store.UpdateSources(func(list []Source) []Source {
			i := slices.IndexFunc(list, func(src Source) bool { return src.Owner == owner && src.Repo == repo })
			if i < 0 {
				list = append(list, Source{Owner: owner, Repo: repo})
				i = len(list) - 1
			}
			src := &list[i]
			// Apps installed earlier stay at their own commit until updated;
			// the source records the newest commit used.
			src.Ref, src.Commit, src.UpdatedAt = req.Ref, req.Commit, time.Now().UTC()
			for _, d := range ok {
				if !slices.Contains(src.Apps, d) {
					src.Apps = append(src.Apps, d)
				}
			}
			slices.Sort(src.Apps)
			return list
		})
		if err != nil {
			slog.Error("recording source", "err", err)
		}
		s.rescanAfterInstall()
	}
	writeJSON(w, map[string]any{"results": results})
}

func (s *Server) installApps(ctx context.Context, owner, repo, sha string, dirs []string) []installResult {
	results := make([]installResult, 0, len(dirs))
	for _, dir := range dirs {
		res := installResult{Dir: dir}
		staged, _, cleanup, err := s.fetchApp(ctx, owner, repo, sha, dir)
		if err == nil {
			err = s.store.Replace(staged, installedDir(owner, repo, dir))
			cleanup()
		}
		if err != nil {
			res.Error = err.Error()
			slog.Warn("install failed", "repo", owner+"/"+repo, "app", dir, "err", err)
		} else {
			res.OK = true
			slog.Info("installed app", "repo", owner+"/"+repo, "app", dir, "commit", sha[:7])
		}
		results = append(results, res)
	}
	return results
}

func (s *Server) rescanAfterInstall() {
	if err := s.Rescan(); err != nil {
		slog.Error("rescan after install", "err", err)
	}
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, map[string]any{"sources": []Source{}, "uploads": 0, "saved": []SavedRepo{}})
		return
	}
	sources, err := s.store.Sources()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sources == nil {
		sources = []Source{}
	}
	uploads := 0
	s.mu.Lock()
	for _, m := range s.modules {
		if m.Source == "upload" {
			uploads++
		}
	}
	for _, f := range s.failed {
		if f.Module.Source == "upload" {
			uploads++
		}
	}
	s.mu.Unlock()
	saved, err := s.store.SavedRepos()
	if err != nil {
		slog.Error("reading saved repositories", "err", err)
	}
	if saved == nil {
		saved = []SavedRepo{}
	}
	writeJSON(w, map[string]any{"sources": sources, "uploads": uploads, "saved": saved})
}

// handleForgetRepo removes a repository from the saved list. Apps already
// installed from it stay installed.
func (s *Server) handleForgetRepo(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	owner, repo, err := ParseRepo(r.URL.Query().Get("repo"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.store.ForgetRepo(owner, repo); err != nil {
		slog.Error("forgetting repository", "err", err)
		http.Error(w, "Couldn't update saved repositories.", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleUpdate moves a source's installed apps to the newest commit of its
// branch. An app that no longer renders keeps its previous version.
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var req struct {
		Repo string `json:"repo"`
	}
	if !readJSONBody(w, r, &req) {
		return
	}
	owner, repo, err := ParseRepo(req.Repo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.installMu.Lock()
	defer s.installMu.Unlock()

	sources, err := s.store.Sources()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(sources, func(src Source) bool { return src.Owner == owner && src.Repo == repo })
	if i < 0 {
		http.Error(w, "No apps are installed from that repository.", http.StatusNotFound)
		return
	}
	src := sources[i]
	sha, err := s.github.Resolve(r.Context(), owner, repo, src.Ref)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if sha == src.Commit {
		writeJSON(w, map[string]any{"commit": sha, "changed": false, "results": []installResult{}})
		return
	}
	results := s.installApps(r.Context(), owner, repo, sha, src.Apps)
	if err := s.store.UpdateSources(func(list []Source) []Source {
		for j := range list {
			if list[j].Owner == owner && list[j].Repo == repo {
				list[j].Commit, list[j].UpdatedAt = sha, time.Now().UTC()
			}
		}
		return list
	}); err != nil {
		slog.Error("recording source", "err", err)
	}
	s.rescanAfterInstall()
	writeJSON(w, map[string]any{"commit": sha, "changed": true, "results": results})
}

// --- uploads

var uploadNameRe = regexp.MustCompile(`[^a-z0-9_]+`)

// handleUpload takes one .star file and an optional config.json as
// multipart form fields "star" and "config". The server picks the folder
// and file name; the uploaded name only suggests it.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, errInstallUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxUploadBytes+16<<10)
	if err := r.ParseMultipartForm(2*maxUploadBytes + 16<<10); err != nil {
		http.Error(w, "File is too large (max 256 KB per file).", http.StatusRequestEntityTooLarge)
		return
	}
	star, starName, err := readUpload(r.MultipartForm, "star")
	if err != nil || star == nil || path.Ext(strings.ToLower(starName)) != ".star" {
		http.Error(w, "Please upload a .star file.", http.StatusBadRequest)
		return
	}
	config, _, err := readUpload(r.MultipartForm, "config")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if config != nil {
		if _, err := configArgs(config); err != nil {
			http.Error(w, "config.json: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	base := uploadNameRe.ReplaceAllString(strings.ToLower(strings.TrimSuffix(path.Base(starName), path.Ext(starName))), "_")
	base = strings.Trim(base, "_")
	if base == "" || len(base) > 40 {
		base = "app"
	}
	suffix := make([]byte, 3)
	rand.Read(suffix)
	folder := base + "-" + hex.EncodeToString(suffix)
	file := base + ".star"

	s.installMu.Lock()
	defer s.installMu.Unlock()
	app := RepoApp{Files: []string{file}}
	contents := map[string][]byte{file: star}
	if config != nil {
		app.Files = append(app.Files, "config.json")
		contents["config.json"] = config
	}
	staged, _, cleanup, err := s.stageFiles(r.Context(), app, func(f string) ([]byte, error) { return contents[f], nil })
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	err = s.store.Replace(staged, filepath.Join(uploadsDir, folder))
	cleanup()
	if err != nil {
		slog.Error("saving upload", "err", err)
		http.Error(w, "Couldn't save the uploaded app.", http.StatusInternalServerError)
		return
	}
	slog.Info("uploaded app", "folder", folder)
	s.rescanAfterInstall()
	writeJSON(w, map[string]string{"id": "upload/" + folder + "/" + file, "name": titleCase(base)})
}

func readUpload(form *multipart.Form, field string) ([]byte, string, error) {
	files := form.File[field]
	if len(files) == 0 {
		return nil, "", nil
	}
	fh := files[0]
	if fh.Size > maxUploadBytes {
		return nil, "", fmt.Errorf("%s is larger than 256 KB", fh.Filename)
	}
	f, err := fh.Open()
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
	if err != nil || len(data) > maxUploadBytes {
		return nil, "", fmt.Errorf("couldn't read %s", fh.Filename)
	}
	return data, fh.Filename, nil
}

// --- removing

// handleRemove deletes an app installed through the API: its whole folder
// (an app directory from a repository, or an upload).
func (s *Server) handleRemove(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, errInstallUnavailable.Error(), http.StatusServiceUnavailable)
		return
	}
	m, ok := s.moduleFromQuery(w, r)
	if !ok {
		return
	}
	if !m.Removable {
		http.Error(w, "Local apps in star_modules can't be removed from the dashboard.", http.StatusForbidden)
		return
	}
	rel, err := s.store.Rel(filepath.Dir(m.StarFilePath))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.installMu.Lock()
	defer s.installMu.Unlock()
	if err := s.store.RemoveAll(rel); err != nil {
		slog.Error("removing app", "module", m.ID, "err", err)
		http.Error(w, "Couldn't remove the app.", http.StatusInternalServerError)
		return
	}
	s.store.SetOverride(m.ID, nil)
	// Installed again later, it starts back in the rotation.
	s.mu.Lock()
	if s.off[m.ID] {
		delete(s.off, m.ID)
		if err := s.saveOffLocked(); err != nil {
			slog.Error("saving the rotation", "err", err)
		}
	}
	s.mu.Unlock()

	// github/<owner>/<repo>/<dir...>: drop the directory from its source.
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if m.Source == "github" && len(parts) >= 4 {
		owner, repo, dir := parts[1], parts[2], strings.Join(parts[3:], "/")
		s.store.UpdateSources(func(list []Source) []Source {
			for i := range list {
				if list[i].Owner == owner && list[i].Repo == repo {
					list[i].Apps = slices.DeleteFunc(list[i].Apps, func(d string) bool { return d == dir })
				}
			}
			return slices.DeleteFunc(list, func(src Source) bool { return len(src.Apps) == 0 })
		})
	}
	slog.Info("removed app", "module", m.ID)
	s.rescanAfterInstall()
	w.WriteHeader(http.StatusNoContent)
}
