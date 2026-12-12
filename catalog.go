package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// A catalog describes every app in a repository at one commit: the text
// from each manifest.yaml plus a guessed category. It lets the Add apps
// screen filter and search all apps at once. Reading manifests runs none of
// the apps' code. A commit never changes, so a catalog is built once, kept
// in memory and in the data folder, and reused.

type catalogEntry struct {
	manifestView
	Category string `json:"category"`
}

type catalogCategory struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type catalogView struct {
	Apps       map[string]catalogEntry `json:"apps"` // keyed by app directory
	Categories []catalogCategory       `json:"categories"`
}

const (
	catalogFetchers = 16              // manifests fetched at once
	catalogTimeout  = 3 * time.Minute // for a whole repository
	maxCatalogs     = 4               // kept in memory
)

// catalogBuild lets requests for the same catalog wait on one build.
type catalogBuild struct {
	done chan struct{}
	apps map[string]catalogEntry
	err  error
}

func catalogFile(sha string) string { return path.Join("catalogs", sha+".json") }

func (s *Server) handleRepoCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireStore(w) {
		return
	}
	q := r.URL.Query()
	owner, repo, err := ParseRepo(q.Get("repo"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sha := q.Get("commit")
	if !shaRe.MatchString(sha) {
		http.Error(w, "Invalid commit.", http.StatusBadRequest)
		return
	}
	apps, err := s.catalog(r.Context(), owner, repo, sha)
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
		}
		return
	}
	v := catalogView{Apps: apps}
	for _, c := range categories {
		v.Categories = append(v.Categories, catalogCategory{c.ID, c.Label})
	}
	v.Categories = append(v.Categories, catalogCategory{otherCategory, "Other"})
	w.Header().Set("Cache-Control", "private, max-age=86400") // pinned to a commit
	writeJSON(w, v)
}

func (s *Server) catalog(ctx context.Context, owner, repo, sha string) (map[string]catalogEntry, error) {
	key := owner + "/" + repo + "@" + sha
	s.mu.Lock()
	b, ok := s.catalogs[key]
	if !ok {
		b = &catalogBuild{done: make(chan struct{})}
		if len(s.catalogs) >= maxCatalogs {
			for k, old := range s.catalogs {
				select {
				case <-old.done:
					delete(s.catalogs, k) // only drop finished builds
				default:
				}
			}
		}
		s.catalogs[key] = b
	}
	s.mu.Unlock()
	if !ok {
		// Build detached from this request, so a closed tab doesn't waste
		// the work for the next visitor.
		go func() {
			bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), catalogTimeout)
			defer cancel()
			b.apps, b.err = s.buildCatalog(bctx, owner, repo, sha)
			if b.err != nil {
				s.mu.Lock()
				delete(s.catalogs, key) // let a later request try again
				s.mu.Unlock()
			}
			close(b.done)
		}()
	}
	select {
	case <-b.done:
		return b.apps, b.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Server) buildCatalog(ctx context.Context, owner, repo, sha string) (map[string]catalogEntry, error) {
	var saved map[string]catalogEntry
	if data, err := s.store.root.ReadFile(catalogFile(sha)); err == nil && json.Unmarshal(data, &saved) == nil && saved != nil {
		return saved, nil
	}
	apps, _, err := s.listApps(ctx, owner, repo, sha)
	if err != nil {
		return nil, err
	}
	out := make(map[string]catalogEntry, len(apps))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, catalogFetchers)
	failed := 0
	for _, a := range apps {
		if !slices.Contains(a.Files, "manifest.yaml") {
			// Without a manifest, the .star file names are the best hint
			// (big_clock.star says more than a folder called bigclock).
			hint := a.Name
			for _, f := range a.Files {
				if path.Ext(f) == ".star" {
					hint += " " + strings.ReplaceAll(strings.TrimSuffix(f, ".star"), "_", " ")
				}
			}
			out[a.Dir] = catalogEntry{Category: categorize(hint, "", "")}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			e := catalogEntry{}
			data, err := s.github.Fetch(ctx, owner, repo, sha, a.Dir+"/manifest.yaml")
			if err == nil {
				m := parseManifest(data)
				e.manifestView = manifestView{Name: m.name, Summary: clip(m.summary, 200), Desc: clip(m.desc, 600), Author: clip(m.author, 100)}
			}
			name := e.Name
			if name == "" {
				name = a.Name
			}
			e.Category = categorize(name, e.Summary, e.Desc)
			mu.Lock()
			out[a.Dir] = e
			if err != nil {
				failed++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A partial catalog is still useful now, but isn't kept: the next build
	// can fill the gaps.
	if failed == 0 {
		if data, err := json.Marshal(out); err == nil {
			if err := s.store.WriteFile(catalogFile(sha), data); err != nil {
				slog.Warn("saving app catalog", "err", err)
			}
		}
	} else {
		slog.Warn("some manifests could not be read", "repo", owner+"/"+repo, "failed", failed)
	}
	return out, nil
}
