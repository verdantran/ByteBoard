package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A long animation can take the server most of a minute to draw. For such an
// app a finished clip is kept ready: its turn is answered with that at once,
// and the next clip is drawn while this one plays.
//
// Only apps that can't tell the time or fetch anything qualify (timeless), so
// a kept clip is never out of date.
const (
	// An app that takes at least this long to draw gets a clip kept.
	slowRender = 5 * time.Second
	// Clips are saved so a restart doesn't start from nothing, but each at
	// most this often: they are large, and the disk may be an SD card.
	clipSaveGap = time.Hour
	clipsDir    = "clips"

	// The most a matrix can take (HTTP_BUFFER_SIZE_MAX in the firmware).
	maxFrameBytes = 512 * 1024
)

type keptClip struct {
	img     []byte
	took    time.Duration
	savedAt time.Time
	drawing bool // its replacement is being drawn
}

var (
	anyLoadRe    = regexp.MustCompile(`\bload\s*\(`)
	moduleLoadRe = regexp.MustCompile(`\bload\s*\(\s*["']([^"']{1,300})["']`)
	// Modules that give the same answer whenever they are asked, or a random
	// one. Anything not listed (time, http, cache, humanize, another file)
	// may depend on the moment.
	timelessModules = map[string]bool{
		"animation.star": true, "encoding/base64.star": true, "encoding/csv.star": true, "encoding/json.star": true,
		"hash.star": true, "math.star": true, "random.star": true, "re.star": true, "render.star": true, "schema.star": true,
	}
)

// timeless reports whether an app's source loads nothing that could make its
// picture go out of date.
func timeless(src []byte) bool {
	code := stripComments(string(src))
	loads := moduleLoadRe.FindAllStringSubmatch(code, -1)
	if len(loads) != len(anyLoadRe.FindAllString(code, -1)) {
		return false // a load this can't read
	}
	for _, l := range loads {
		if !timelessModules[l[1]] {
			return false
		}
	}
	return true
}

// clipKey names an app's clip by its code and settings, so a change to either
// makes the old clip unusable. It is "" for an app that can't have one.
func clipKey(m Module) string {
	src, err := os.ReadFile(m.StarFilePath)
	if err != nil || !timeless(src) {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%q %q ", m.ID, m.args)
	h.Write(src)
	return hex.EncodeToString(h.Sum(nil))
}

func clipFile(key string) string { return clipsDir + "/" + key + ".webp" }

// syncClips matches the kept clips to the installed apps: saved ones are
// loaded, and those of apps that were removed or changed are deleted.
func (s *Server) syncClips(modules []Module) {
	keys := map[string]bool{}
	for _, m := range modules {
		if k := clipKey(m); k != "" {
			keys[k] = true
		}
	}
	s.clipMu.Lock()
	defer s.clipMu.Unlock()
	s.clipKeys = keys
	for k := range s.clips {
		if !keys[k] {
			delete(s.clips, k)
		}
	}
	if s.store == nil {
		return
	}
	files, _ := fs.ReadDir(s.store.root.FS(), clipsDir) // no folder: no clips yet
	for _, f := range files {
		key := strings.TrimSuffix(f.Name(), ".webp")
		if !keys[key] {
			s.store.RemoveAll(filepath.Join(clipsDir, f.Name()))
			continue
		}
		if s.clips[key] != nil {
			continue
		}
		if img, err := s.store.ReadFile(clipFile(key)); err == nil && len(img) > 0 && len(img) <= maxFrameBytes {
			c := &keptClip{img: img}
			if info, err := f.Info(); err == nil {
				c.savedAt = info.ModTime()
			}
			s.clips[key] = c
		}
	}
}

// keepClip notes a finished render: a slow one becomes the app's clip, and a
// quick one means the app doesn't need one.
func (s *Server) keepClip(key string, img []byte, took time.Duration) {
	s.clipMu.Lock()
	defer s.clipMu.Unlock()
	if key == "" || !s.clipKeys[key] { // not installed, or not with these settings
		return
	}
	c := s.clips[key]
	if took < s.slowRender {
		if c != nil {
			delete(s.clips, key)
			if s.store != nil {
				s.store.RemoveAll(clipFile(key))
			}
		}
		return
	}
	if c == nil {
		c = &keptClip{}
		s.clips[key] = c
	}
	c.img, c.took = img, took
	if s.store == nil || time.Since(c.savedAt) < clipSaveGap {
		return
	}
	c.savedAt = time.Now() // even if it fails, so a full disk isn't tried every time
	tmp := clipFile(key) + ".tmp"
	err := s.store.WriteFile(tmp, img)
	if err == nil {
		err = s.store.root.Rename(tmp, clipFile(key))
	}
	if err != nil {
		slog.Warn("couldn't save a ready-made clip; it will be drawn again after a restart", "err", err)
	}
}

// readyClip is the app's kept clip, or nil.
func (s *Server) readyClip(m Module) *Frame {
	key := clipKey(m)
	s.clipMu.Lock()
	defer s.clipMu.Unlock()
	if c := s.clips[key]; c != nil {
		return &Frame{Module: m, Image: c.img, Took: c.took}
	}
	return nil
}

// renderToShow is render for a picture on its way to a matrix: it uses the
// app's clip if there is one, and has the next drawn. If the app comes round
// again before that is done, the same clip plays again.
func (s *Server) renderToShow(ctx context.Context, m Module) ([]byte, time.Duration, error) {
	if f := s.readyClip(m); f != nil {
		s.drawNextClip(m)
		return f.Image, f.Took, nil
	}
	img, took, err := s.render(ctx, m)
	if err == nil {
		s.drawNextClip(m) // does nothing unless that was slow enough to keep
	}
	return img, took, err
}

// drawNextClip draws a replacement for the app's clip in the background, one
// app at a time.
func (s *Server) drawNextClip(m Module) {
	key := clipKey(m)
	s.clipMu.Lock()
	defer s.clipMu.Unlock()
	c := s.clips[key]
	if c == nil || c.drawing {
		return
	}
	c.drawing = true
	go func() {
		s.clipSem <- struct{}{}
		defer func() { <-s.clipSem }()
		// The renderer's own time limit applies. A failure keeps the old clip;
		// the next time the app plays is the next try.
		if _, _, err := s.render(context.Background(), m); err != nil {
			slog.Warn("couldn't draw the next clip; keeping the last one", "module", m.ID, "err", err)
		}
		s.clipMu.Lock()
		c.drawing = false
		s.clipMu.Unlock()
	}()
}
