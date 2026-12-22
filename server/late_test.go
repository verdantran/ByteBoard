package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// slowRenderer holds slow.star until it is let go, and gives up on it if its
// context ends, as the real one does.
type slowRenderer struct {
	fakeRenderer
	release chan struct{}
	started atomic.Int32
}

func (r *slowRenderer) Render(ctx context.Context, m Module) ([]byte, error) {
	if filepath.Base(m.StarFilePath) == "slow.star" {
		r.started.Add(1)
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.fakeRenderer.Render(ctx, m)
}

func slowServer(t *testing.T, files ...string) (*Server, *slowRenderer) {
	t.Helper()
	s := newTestServer(t, files)
	r := &slowRenderer{release: make(chan struct{})}
	s.renderer = r
	s.patience = 20 * time.Millisecond
	return s, r
}

func nextName(t *testing.T, s *Server) string {
	t.Helper()
	m, _, err := s.RenderNext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(m.StarFilePath)
}

func TestSlowRenderKeepsThePictureUntilReady(t *testing.T) {
	s, r := slowServer(t, "a.star", "slow.star", "z.star")
	if got := nextName(t, s); got != "a.star" {
		t.Fatalf("first = %s", got)
	}
	for range 3 {
		if got := nextName(t, s); got != "a.star" {
			t.Fatalf("while slow.star renders, got %s, want a.star again", got)
		}
	}
	close(r.release)
	s.patience = 5 * time.Second
	if got := nextName(t, s); got != "slow.star" {
		t.Fatalf("once ready, got %s, want slow.star", got)
	}
	if got := nextName(t, s); got != "z.star" {
		t.Fatalf("after slow.star, got %s, want z.star", got)
	}
	if n := r.started.Load(); n != 1 {
		t.Fatalf("slow.star was started %d times, want 1", n)
	}
}

func TestRenderSurvivesTheCallerHangingUp(t *testing.T) {
	s, r := slowServer(t, "slow.star") // nothing showing yet, so the caller waits
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := s.RenderNext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the caller's own deadline", err)
	}
	close(r.release)
	if got := nextName(t, s); got != "slow.star" {
		t.Fatalf("got %s, want slow.star", got)
	}
	if n := r.started.Load(); n != 1 {
		t.Fatalf("slow.star was started %d times, want 1", n)
	}
}

func TestLateRenderGoesOutOfDate(t *testing.T) {
	s, _ := slowServer(t, "a.star")
	old := &lateRender{done: make(chan struct{}), m: Module{StarFilePath: "old.star"}, at: time.Now().Add(-2 * lateRenderLife)}
	close(old.done)
	s.keepLate(old)
	if got := nextName(t, s); got != "a.star" {
		t.Fatalf("got %s, want a fresh a.star", got)
	}
}

// The error for a render that ran out of time says what happened, and pixlet
// is told the server's limit rather than keeping its own.
func TestRenderTimeout(t *testing.T) {
	dir := t.TempDir()
	bin, args := filepath.Join(dir, "pixlet"), filepath.Join(dir, "args")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$@\" > "+args+"\nexec sleep 10\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := PixletRenderer{Bin: bin, Timeout: 300 * time.Millisecond}.Render(context.Background(), Module{StarFilePath: "x.star"})
	if err == nil || !strings.Contains(err.Error(), "took longer than 300ms") || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(args); !strings.Contains(string(got), "--timeout 5.3s") {
		t.Fatalf("pixlet was run with %q", got)
	}
}
