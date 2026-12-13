package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	githubDir   = "github"
	uploadsDir  = "uploads"
	stagingDir  = "tmp"
	overridesFn = "config-overrides.json"
	sourcesFn   = "sources.json"
	savedFn     = "repos.json"
)

// Store is the writable data directory: config saved from the dashboard,
// apps installed from GitHub, uploads and the record of sources. The app
// folder (star_modules) is never written to, so it can be mounted read-only.
//
// Every write goes through an os.Root, so no path, however it was built,
// can reach outside the data directory.
type Store struct {
	dir  string
	root *os.Root
	mu   sync.Mutex
}

// Source is a GitHub repository apps were installed from.
type Source struct {
	Owner     string    `json:"owner"`
	Repo      string    `json:"repo"`
	Ref       string    `json:"ref"`
	Commit    string    `json:"commit"`
	Apps      []string  `json:"apps"` // app directories inside the repository
	UpdatedAt time.Time `json:"updatedAt"`
}

func (s Source) Key() string { return s.Owner + "/" + s.Repo }

// OpenStore opens (creating if needed) the data directory and checks it is writable.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating data directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, root: root}
	for _, d := range []string{githubDir, uploadsDir, stagingDir} {
		if err := root.MkdirAll(d, 0o755); err != nil {
			root.Close()
			return nil, fmt.Errorf("data directory is not writable: %w", err)
		}
	}
	// Staging is scratch space; anything left from a crash is junk.
	entries, _ := fs.ReadDir(root.FS(), stagingDir)
	for _, e := range entries {
		root.RemoveAll(filepath.Join(stagingDir, e.Name()))
	}
	return s, nil
}

// Roots are the directories installed apps live in.
func (s *Store) Roots() []ModuleRoot {
	return []ModuleRoot{
		{Label: "github", Dir: filepath.Join(s.dir, githubDir), Source: "github", Removable: true, Optional: true},
		{Label: "upload", Dir: filepath.Join(s.dir, uploadsDir), Source: "upload", Removable: true, Optional: true},
	}
}

func (s *Store) readJSON(name string, v any) error {
	data, err := s.root.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// writeJSON writes atomically: a temporary file renamed over the old one.
func (s *Store) writeJSON(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := s.root.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return s.root.Rename(tmp, name)
}

func (s *Store) Overrides() (map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]json.RawMessage{}
	return m, s.readJSON(overridesFn, &m)
}

// SetOverride saves config for one module; nil removes it.
func (s *Store) SetOverride(id string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]json.RawMessage{}
	if err := s.readJSON(overridesFn, &m); err != nil {
		return err
	}
	if raw == nil {
		delete(m, id)
	} else {
		m[id] = raw
	}
	return s.writeJSON(overridesFn, m)
}

func (s *Store) Sources() ([]Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Source
	return list, s.readJSON(sourcesFn, &list)
}

// UpdateSources applies fn to the source list and saves the result.
func (s *Store) UpdateSources(fn func([]Source) []Source) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Source
	if err := s.readJSON(sourcesFn, &list); err != nil {
		return err
	}
	return s.writeJSON(sourcesFn, fn(list))
}

// Staging returns a fresh scratch directory (relative to the store) and a
// cleanup function that removes it.
func (s *Store) Staging() (string, func(), error) {
	b := make([]byte, 8)
	rand.Read(b)
	rel := filepath.Join(stagingDir, hex.EncodeToString(b))
	if err := s.root.MkdirAll(rel, 0o755); err != nil {
		return "", nil, err
	}
	return rel, func() { s.root.RemoveAll(rel) }, nil
}

// Abs turns a store-relative path into a filesystem path, for pixlet.
func (s *Store) Abs(rel string) string { return filepath.Join(s.dir, rel) }

// Replace moves a staged directory to dst, replacing whatever was there.
func (s *Store) Replace(staged, dst string) error {
	if err := s.root.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := s.root.RemoveAll(dst); err != nil {
		return err
	}
	return s.root.Rename(staged, dst)
}

func (s *Store) WriteFile(rel string, data []byte) error {
	if err := s.root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return err
	}
	return s.root.WriteFile(rel, data, 0o644)
}

func (s *Store) ReadFile(rel string) ([]byte, error) { return s.root.ReadFile(rel) }

func (s *Store) RemoveAll(rel string) error { return s.root.RemoveAll(rel) }

// Rel converts an absolute path inside the store back to a store-relative one.
func (s *Store) Rel(abs string) (string, error) {
	rel, err := filepath.Rel(s.dir, abs)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path %q is not inside the data directory", abs)
	}
	return rel, nil
}

// SavedRepo is a repository someone browsed, kept so it can be picked again.
type SavedRepo struct {
	Owner  string    `json:"owner"`
	Repo   string    `json:"repo"`
	Ref    string    `json:"ref"`
	UsedAt time.Time `json:"usedAt"`
}

const maxSavedRepos = 20

func (s *Store) SavedRepos() ([]SavedRepo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rs []SavedRepo
	return rs, s.readJSON(savedFn, &rs)
}

// SaveRepo puts a repository at the top of the saved list, most recent first.
func (s *Store) SaveRepo(r SavedRepo) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rs []SavedRepo
	if err := s.readJSON(savedFn, &rs); err != nil {
		return err
	}
	rs = slices.DeleteFunc(rs, func(x SavedRepo) bool { return strings.EqualFold(x.Owner+"/"+x.Repo, r.Owner+"/"+r.Repo) })
	rs = append([]SavedRepo{r}, rs...)
	if len(rs) > maxSavedRepos {
		rs = rs[:maxSavedRepos]
	}
	return s.writeJSON(savedFn, rs)
}

func (s *Store) ForgetRepo(owner, repo string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rs []SavedRepo
	if err := s.readJSON(savedFn, &rs); err != nil {
		return err
	}
	rs = slices.DeleteFunc(rs, func(x SavedRepo) bool { return strings.EqualFold(x.Owner+"/"+x.Repo, owner+"/"+repo) })
	return s.writeJSON(savedFn, rs)
}
