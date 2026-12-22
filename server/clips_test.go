package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// clipRenderer numbers its pictures, so a test can tell one clip from the
// next, and takes 30 ms over slow.star.
type clipRenderer struct {
	fakeRenderer
	n    atomic.Int32
	hold atomic.Pointer[chan struct{}] // while set, slow.star waits for it
	size atomic.Int32                  // of slow.star's pictures, if not 0
}

func (r *clipRenderer) Render(_ context.Context, m Module) ([]byte, error) {
	if filepath.Base(m.StarFilePath) != "slow.star" {
		return []byte("quick"), nil
	}
	if h := r.hold.Load(); h != nil {
		<-*h
	}
	time.Sleep(30 * time.Millisecond)
	if n := r.size.Load(); n > 0 {
		return make([]byte, n), nil
	}
	return []byte("clip " + strconv.Itoa(int(r.n.Add(1)))), nil
}

func clipServer(t *testing.T, dir string, st *Store, r *clipRenderer) *Server {
	t.Helper()
	s, err := NewServer(dir, r, WithStore(st), func(s *Server) { s.slowRender = 20 * time.Millisecond })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func clipFixture(t *testing.T, src string) (*Server, *clipRenderer, string, *Store) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "slow.star"), src)
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &clipRenderer{}
	return clipServer(t, dir, st, r), r, dir, st
}

func play(t *testing.T, s *Server) string {
	t.Helper()
	_, img, err := s.RenderNext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(img)
}

// settle waits until no clip is being drawn.
func settle(t *testing.T, s *Server) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		busy := false
		s.clipMu.Lock()
		for _, c := range s.clips {
			busy = busy || c.drawing
		}
		s.clipMu.Unlock()
		if !busy {
			return
		}
	}
	t.Fatal("still drawing")
}

const timelessApp = `load("random.star", "random")` + "\n" + `load("render.star", "render")`

func TestSlowAppPlaysFromAReadyClip(t *testing.T) {
	s, r, dir, st := clipFixture(t, timelessApp)
	if got := play(t, s); got != "clip 1" {
		t.Fatalf("first = %q", got)
	}
	settle(t, s)

	// The next is ready, so it doesn't wait for the renderer.
	hold := make(chan struct{})
	r.hold.Store(&hold)
	for range 2 { // and plays again if its replacement isn't done
		if got := play(t, s); got != "clip 2" {
			t.Fatalf("got %q, want the ready clip 2", got)
		}
	}
	r.hold.Store(nil)
	close(hold)
	settle(t, s)
	if got := play(t, s); got != "clip 3" {
		t.Fatalf("got %q, want a new clip", got)
	}
	settle(t, s)

	// A restart has the saved one.
	s2 := clipServer(t, dir, st, r)
	if got := play(t, s2); got != "clip 1" {
		t.Fatalf("after a restart got %q, want the saved clip 1", got)
	}
	settle(t, s2)

	// New code: the old clip is gone, from the disk too.
	writeFile(t, filepath.Join(dir, "slow.star"), timelessApp+"\n# changed\nx = 1")
	if err := s2.Rescan(); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(st.Abs(clipsDir)); len(files) != 0 || len(s2.clips) != 0 {
		t.Fatalf("%d saved and %d kept clips left after the app changed", len(files), len(s2.clips))
	}
}

func TestOnlyTimelessAppsKeepAClip(t *testing.T) {
	s, _, _, _ := clipFixture(t, timelessApp+"\n"+`load("time.star", "time")`)
	play(t, s)
	if len(s.clips) != 0 {
		t.Fatal("kept a clip of an app that can tell the time")
	}
	for src, want := range map[string]bool{
		timelessApp:                       true,
		`load('math.star', 'math')`:       true,
		`# load("time.star", "time")`:     true,
		`load("http.star", "http")`:       false,
		`load('time.star', 'time')`:       false,
		`load("humanize.star", "h")`:      false,
		`load("other_file.star", "x")`:    false,
		"load(\n  \"time.star\", \"t\")":  false,
		`load("""time.star""", "time")`:   false,
		`load("math.star", "m"); load(x)`: false,
	} {
		if got := timeless([]byte(src)); got != want {
			t.Errorf("timeless(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestPictureTooLargeForAMatrix(t *testing.T) {
	s, r, _, _ := clipFixture(t, timelessApp)
	play(t, s)
	settle(t, s)
	// A replacement that is too large leaves the clip there was.
	r.size.Store(maxFrameBytes + 1)
	play(t, s)
	settle(t, s)
	if got := play(t, s); got != "clip 2" {
		t.Fatalf("got %d bytes, want clip 2", len(got))
	}
	settle(t, s)

	s, r, _, _ = clipFixture(t, timelessApp)
	r.size.Store(maxFrameBytes + 1)
	if _, _, err := s.RenderNext(context.Background()); err == nil {
		t.Fatal("a picture too large was sent")
	}
	if len(s.failed) != 1 || !strings.Contains(s.failed[0].Error, "513 KB") {
		t.Fatalf("failed = %+v", s.failed)
	}
}
