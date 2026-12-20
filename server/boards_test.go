package main

import (
	"net/http"
	"testing"
	"time"
)

func TestActionsReachOneBoardOrAll(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star", "d.star"})
	desk, deskToken := pair(t, h, "Desk")
	hall, hallToken := pair(t, h, "Hall")
	next := func(tok string) string {
		t.Helper()
		rec := deviceDo(h, "/api/device/next", tok, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("next: %d %s", rec.Code, rec.Body)
		}
		return rec.Header().Get("X-App-Id")
	}
	advance := func(tok string) int64 {
		t.Helper()
		return decode[DeviceState](t, deviceDo(h, "/api/device/events", tok, nil)).Advance
	}
	next(deskToken)
	next(hallToken)

	// A message for one board: only it is told to fetch, and only it gets it.
	deskAdv, hallAdv := advance(deskToken), advance(hallToken)
	if rec := do(h, "POST", "/api/message", `{"text":"Tea?","device":"`+desk+`"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("message to one: %d %s", rec.Code, rec.Body)
	}
	if advance(deskToken) == deskAdv || advance(hallToken) != hallAdv {
		t.Fatalf("advance after a message to Desk: desk %d→%d, hall %d→%d", deskAdv, advance(deskToken), hallAdv, advance(hallToken))
	}
	if got := next(hallToken); got == messageID {
		t.Fatal("the other board got the message")
	}
	if got := next(deskToken); got != messageID {
		t.Fatalf("Desk got %s, want the message", got)
	}
	if got := next(deskToken); got == messageID {
		t.Fatal("the message was served twice")
	}
	// The dashboard can see what each board has on it.
	if rec := do(h, "GET", "/api/apps/current?device="+hall, "", nil); rec.Header().Get("X-App-Id") == messageID {
		t.Fatal("current for Hall is the message")
	}
	if rec := do(h, "POST", "/api/message", `{"text":"Tea?","device":"`+desk+`"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("message again: %d", rec.Code)
	}
	next(deskToken)
	if rec := do(h, "GET", "/api/apps/current?device="+desk, "", nil); rec.Header().Get("X-App-Id") != messageID {
		t.Fatalf("current for Desk = %s", rec.Header().Get("X-App-Id"))
	}
	for _, d := range decode[[]deviceView](t, do(h, "GET", "/api/devices", "", bearer)) {
		if d.Showing == nil || (d.ID == desk) != (d.Showing.ID == messageID) {
			t.Errorf("%s is said to show %+v", d.Name, d.Showing)
		}
	}

	// A message for all boards reaches each of them, not just the first to ask.
	deskAdv, hallAdv = advance(deskToken), advance(hallToken)
	if rec := do(h, "POST", "/api/message", `{"text":"Dinner","device":"all"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("message to all: %d %s", rec.Code, rec.Body)
	}
	if advance(deskToken) == deskAdv || advance(hallToken) == hallAdv {
		t.Fatal("a message to all didn't tell both boards to fetch")
	}
	if a, b := next(deskToken), next(hallToken); a != messageID || b != messageID {
		t.Fatalf("message to all: Desk got %s, Hall got %s", a, b)
	}
	if a, b := next(deskToken), next(hallToken); a == messageID || b == messageID {
		t.Fatal("a message to all was served twice")
	}

	// Show and skip go the same way.
	if rec := do(h, "POST", "/api/apps/show?id=local/d.star&device="+hall, "", bearer); rec.Code != http.StatusOK {
		t.Fatalf("show on one: %d %s", rec.Code, rec.Body)
	}
	if got := next(hallToken); got != "local/d.star" {
		t.Fatalf("Hall got %s, want the app shown", got)
	}
	hallAdv = advance(hallToken)
	skipped := decode[appView](t, do(h, "POST", "/api/apps/skip?device="+desk, "", bearer))
	if advance(hallToken) != hallAdv {
		t.Fatal("a skip on Desk told Hall to fetch")
	}
	if got := next(deskToken); got != skipped.ID {
		t.Fatalf("Desk got %s after its skip, want %s", got, skipped.ID)
	}
	skipped = decode[appView](t, do(h, "POST", "/api/apps/skip", "", bearer))
	if a, b := next(deskToken), next(hallToken); a != skipped.ID || b != skipped.ID {
		t.Fatalf("skip for all: Desk got %s, Hall got %s, want %s", a, b, skipped.ID)
	}

	// A board that isn't paired is refused, and nothing is queued.
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/message", `{"text":"hi","device":"nope"}`},
		{"POST", "/api/apps/skip?device=nope", ""},
		{"POST", "/api/apps/show?id=local/a.star&device=nope", ""},
	} {
		if rec := do(h, c.method, c.path, c.body, bearer); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", c.method, c.path, rec.Code)
		}
	}

	// Something nobody fetched goes stale.
	now := time.Now()
	s.now = func() time.Time { return now }
	if rec := do(h, "POST", "/api/message", `{"text":"Old news","device":"`+desk+`"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("message: %d", rec.Code)
	}
	now = now.Add(queuedFor + time.Second)
	if got := next(deskToken); got == messageID {
		t.Fatal("a stale message was shown")
	}
}

func TestIdentifyShowsABoardItsName(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star"})
	id, token := pair(t, h, "Kitchen")
	identify := func(auth map[string]string, device string) int {
		return do(h, "POST", "/api/devices/"+device+"/identify", "", auth).Code
	}
	if code := identify(nil, id); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
	if code := identify(bearer, "nope"); code != http.StatusNotFound {
		t.Fatalf("unknown board: %d", code)
	}
	if code := identify(bearer, id); code != http.StatusConflict {
		t.Fatalf("a board that isn't connected: %d", code)
	}
	playing := deviceDo(h, "/api/device/next", token, nil).Header().Get("X-App-Id")
	first := decode[DeviceState](t, deviceDo(h, "/api/device/events", token, nil))
	got := make(chan DeviceState, 1)
	go func() {
		got <- decode[DeviceState](t, deviceDo(h, "/api/device/events?v="+itoa(first.Version), token, nil))
	}()
	waitForWaiting(t, s)
	if code := identify(bearer, id); code != http.StatusNoContent {
		t.Fatalf("identify: %d", code)
	}
	select {
	case ev := <-got:
		if ev.Advance == first.Advance {
			t.Fatal("the board wasn't told to fetch")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the board wasn't woken")
	}
	rec := deviceDo(h, "/api/device/next", token, nil)
	if rec.Header().Get("X-App-Id") != messageID {
		t.Fatalf("the board got %s, want its name", rec.Header().Get("X-App-Id"))
	}
	s.mu.Lock()
	a := s.reacting[id]
	s.mu.Unlock()
	if a == nil || len(a.frame.Module.args) == 0 || a.frame.Module.args[0] != "text=Kitchen" {
		t.Fatalf("the name on show = %+v", a)
	}
	// When its time is up the board is handed back what it was playing.
	s.endReaction(id, a.gen)
	if got := deviceDo(h, "/api/device/next", token, nil).Header().Get("X-App-Id"); got != playing {
		t.Fatalf("after its name the board got %s, want %s back", got, playing)
	}
}
