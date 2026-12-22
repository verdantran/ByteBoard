package main

import (
	"context"
	"time"
)

// A matrix gives up on a request after 10 s. An app that takes longer to
// render must not be tied to the request that asked for it: it would be
// stopped when the matrix hung up, and started again from nothing by the next
// request, for ever.
const (
	// How long a request waits for a render before it is answered with what
	// is already showing.
	renderPatience = 7 * time.Second
	// A finished render that nobody has collected for this long is out of
	// date (a clock would be wrong), and is dropped.
	lateRenderLife = time.Minute
)

// lateRender is a turn of the rotation that may outlive the request that
// started it. The results may be read once done is closed.
type lateRender struct {
	done chan struct{}
	m    Module
	img  []byte
	err  error
	at   time.Time
}

func (l *lateRender) finished() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// RenderNext returns the next frame of the rotation. If that takes too long
// it returns the current frame instead, and the render carries on: the next
// call gets it.
func (s *Server) RenderNext(ctx context.Context) (Module, []byte, error) {
	s.mu.Lock()
	var l *lateRender
	for l == nil && len(s.late) > 0 {
		if next := s.late[0]; !next.finished() || time.Since(next.at) < lateRenderLife {
			l = next
		}
		s.late = s.late[1:]
	}
	showing := s.current
	s.mu.Unlock()

	if l == nil {
		l = &lateRender{done: make(chan struct{})}
		go func() {
			defer close(l.done)
			// The renderer's own time limit still applies.
			l.m, l.img, l.err = s.renderTurn(context.WithoutCancel(ctx))
			l.at = time.Now()
		}()
	}

	var tooLong <-chan time.Time
	if showing != nil { // with nothing to show instead, wait as long as the caller does
		t := time.NewTimer(s.patience)
		defer t.Stop()
		tooLong = t.C
	}
	select {
	case <-l.done:
		return l.m, l.img, l.err
	case <-tooLong:
		s.keepLate(l)
		return showing.Module, showing.Image, nil
	case <-ctx.Done():
		s.keepLate(l)
		return Module{}, nil, ctx.Err()
	}
}

func (s *Server) keepLate(l *lateRender) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.late = append(s.late, l)
}
