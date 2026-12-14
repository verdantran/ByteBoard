package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Firmware releases on GitHub.
//
// A release is a tag firmware-v1.2.3 with two files attached: firmware.bin
// and firmware.bin.sig, the release key's signature of it (the workflow in
// .github/workflows/firmware-release.yaml makes them). About once a day the
// server looks for a newer one than the image it holds, checks the
// signature, and stores it as an upload would be. Devices are then prompted
// as usual; nothing installs by itself.

const (
	defaultFirmwareRepo = "verdantran/ByteBoard"
	releaseTagPrefix    = "firmware-v"
	releaseImageName    = "firmware.bin"
	releaseSigName      = "firmware.bin.sig"
	maxSignatureBytes   = 256

	releaseCheckEvery = 24 * time.Hour
	releaseFirstCheck = time.Minute // after start-up, so it doesn't slow it
)

// releaseState is what is kept about the checks.
type releaseState struct {
	Off       bool      `json:"off,omitempty"` // automatic checks are turned off
	CheckedAt time.Time `json:"checkedAt"`
	Latest    string    `json:"latest,omitempty"` // the newest release seen
	Error     string    `json:"error,omitempty"`  // why the last check failed
}

// releaseView is the same for the dashboard.
type releaseView struct {
	Available bool       `json:"available"` // this server can reach GitHub for them
	Repo      string     `json:"repo"`
	Auto      bool       `json:"auto"`
	CheckedAt *time.Time `json:"checkedAt"`
	Latest    string     `json:"latest,omitempty"`
	Error     string     `json:"error,omitempty"`
}

func (s *Server) releaseView(st releaseState) releaseView {
	v := releaseView{Available: s.github != nil && s.store != nil, Repo: s.firmwareRepo, Auto: !st.Off, Latest: st.Latest, Error: st.Error}
	if !st.CheckedAt.IsZero() {
		v.CheckedAt = &st.CheckedAt
	}
	return v
}

// firmwareRelease is a release found on GitHub.
type firmwareRelease struct {
	Version string
	Image   int64 // asset ids
	Sig     int64
}

// LatestFirmware finds the newest firmware release of a repository, or nil
// if it has none.
func (g *GitHub) LatestFirmware(ctx context.Context, owner, repo string) (*firmwareRelease, error) {
	data, err := g.get(ctx, fmt.Sprintf("%s/repos/%s/%s/releases?per_page=30", g.API, owner, repo), "application/vnd.github+json", 2<<20)
	if err != nil {
		return nil, err
	}
	var list []struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, errors.New("GitHub's list of releases couldn't be read.")
	}
	var best *firmwareRelease
	for _, r := range list {
		version, ok := strings.CutPrefix(r.Tag, releaseTagPrefix)
		if _, numbered := parseVersion(version); !ok || !numbered || strings.ContainsAny(version, "-+") || r.Draft || r.Prerelease {
			continue
		}
		rel := &firmwareRelease{Version: version}
		for _, a := range r.Assets {
			switch a.Name {
			case releaseImageName:
				rel.Image = a.ID
			case releaseSigName:
				rel.Sig = a.ID
			}
		}
		if rel.Image == 0 || rel.Sig == 0 {
			continue // not finished uploading, or not made by the workflow
		}
		if best == nil || versionNewer(rel.Version, best.Version) {
			best = rel
		}
	}
	return best, nil
}

// asset downloads a release's file. GitHub answers with a redirect to its
// file store, which the client follows (without the token).
func (g *GitHub) asset(ctx context.Context, owner, repo string, id, limit int64) ([]byte, error) {
	return g.get(ctx, fmt.Sprintf("%s/repos/%s/%s/releases/assets/%d", g.API, owner, repo, id), "application/octet-stream", limit)
}

// CheckFirmwareRelease looks for a newer release than the stored firmware
// and stores it if there is one. It returns the version it stored, or "".
func (s *Server) CheckFirmwareRelease(ctx context.Context) (string, error) {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()

	stored, latest, err := s.fetchRelease(ctx)
	s.mu.Lock()
	s.releases.CheckedAt = s.now()
	s.releases.Error = ""
	if err != nil {
		s.releases.Error = err.Error()
	} else {
		s.releases.Latest = latest
	}
	if serr := s.saveFirmwareLocked(); serr != nil {
		slog.Error("saving firmware details", "err", serr)
	}
	s.mu.Unlock()
	return stored, err
}

func (s *Server) fetchRelease(ctx context.Context) (stored, latest string, err error) {
	if s.github == nil || s.store == nil {
		return "", "", errors.New("Fetching releases needs a writable data folder (DATA_DIR).")
	}
	owner, repo, err := ParseRepo(s.firmwareRepo)
	if err != nil {
		return "", "", errors.New("FIRMWARE_REPO isn't a GitHub repository like owner/repo.")
	}
	rel, err := s.github.LatestFirmware(ctx, owner, repo)
	if err != nil || rel == nil {
		return "", "", err
	}
	s.mu.Lock()
	have := s.firmware
	s.mu.Unlock()
	if have != nil && !versionNewer(rel.Version, have.Version) {
		return "", rel.Version, nil // what's stored is as new, or isn't a release to compare with
	}
	img, err := s.github.asset(ctx, owner, repo, rel.Image, maxFirmwareBytes)
	if err != nil {
		return "", rel.Version, err
	}
	sig, err := s.github.asset(ctx, owner, repo, rel.Sig, maxSignatureBytes)
	if err != nil {
		return "", rel.Version, err
	}
	if !releaseSigned(img, sig) {
		return "", rel.Version, fmt.Errorf("Release %s isn't signed with ByteBoard's release key, so it was left alone.", rel.Version)
	}
	if v, err := inspectFirmware(img); err != nil || v != rel.Version {
		return "", rel.Version, fmt.Errorf("Release %s holds a different image than its name says, so it was left alone.", rel.Version)
	}
	if _, err := s.storeFirmware(img, sig, "release"); err != nil {
		return "", rel.Version, err
	}
	return rel.Version, rel.Version, nil
}

// WatchReleases checks for a release soon after start-up and then daily,
// while automatic checks are on. It returns when ctx ends.
func (s *Server) WatchReleases(ctx context.Context) {
	if s.github == nil || s.store == nil {
		return
	}
	t := time.NewTimer(releaseFirstCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		due := !s.releases.Off && s.now().Sub(s.releases.CheckedAt) >= releaseCheckEvery
		s.mu.Unlock()
		if due {
			if v, err := s.CheckFirmwareRelease(ctx); err != nil {
				slog.Warn("checking for a firmware release", "err", err)
			} else if v != "" {
				slog.Info("firmware release fetched", "version", v)
			}
		}
		t.Reset(time.Hour)
	}
}

// --- admin endpoints

// handleCheckFirmware looks for a release now.
func (s *Server) handleCheckFirmware(w http.ResponseWriter, r *http.Request) {
	if _, err := s.CheckFirmwareRelease(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	s.handleGetFirmware(w, r)
}

// handlePutReleases turns the automatic check on or off.
func (s *Server) handlePutReleases(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.Error(w, "Firmware updates require a writable data folder (DATA_DIR).", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Auto *bool `json:"auto"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Auto == nil {
		http.Error(w, `Expected {"auto": true or false}.`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	old := s.releases.Off
	s.releases.Off = !*body.Auto
	if err := s.saveFirmwareLocked(); err != nil {
		s.releases.Off = old
		s.mu.Unlock()
		slog.Error("saving firmware details", "err", err)
		http.Error(w, "Couldn't save that.", http.StatusInternalServerError)
		return
	}
	s.mu.Unlock()
	s.handleGetFirmware(w, r)
}
