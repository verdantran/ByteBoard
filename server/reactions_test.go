package main

import (
	"net/http"
	"testing"
	"time"
)

type reactionsView struct {
	Tiles   []ReactionTile
	Presets []reactionPreset
}

func TestReactionPresetsAreBuiltIn(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star"})
	for _, p := range presets {
		rec := do(h, "GET", "/api/reactions/presets/"+p.ID, "", nil)
		body := rec.Body.Bytes()
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" || len(body) < 12 || string(body[:4]) != "RIFF" {
			t.Errorf("preset %s: %d, %d bytes", p.ID, rec.Code, len(body))
		}
	}
	// A browser that has the drawing asks whether it is still current.
	for _, p := range presets {
		if p.V == "" {
			t.Errorf("preset %s has no version", p.ID)
		}
	}
	first := do(h, "GET", "/api/reactions/presets/heart", "", nil)
	etag := first.Header().Get("ETag")
	if etag == "" || first.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("ETag %q, Cache-Control %q", etag, first.Header().Get("Cache-Control"))
	}
	if rec := do(h, "GET", "/api/reactions/presets/heart", "", map[string]string{"If-None-Match": etag}); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("unchanged drawing: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec := do(h, "GET", "/api/reactions/presets/heart", "", map[string]string{"If-None-Match": `"old"`}); rec.Code != http.StatusOK {
		t.Fatalf("changed drawing: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/reactions/presets/nope", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown preset: %d", rec.Code)
	}
}

func TestReactionTilesAreConfigurable(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star", "b.star"})
	if rec := do(h, "GET", "/api/reactions", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
	// Before anything is saved, every preset is on the page.
	first := decode[reactionsView](t, do(h, "GET", "/api/reactions", "", bearer))
	if len(first.Tiles) != len(presets) || first.Tiles[0].Seconds != defaultReactionSeconds {
		t.Fatalf("defaults = %+v", first.Tiles)
	}
	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))

	for body, want := range map[string]int{
		`{"tiles":[{"kind":"preset","preset":"nope"}]}`:               http.StatusBadRequest,
		`{"tiles":[{"kind":"app","app":"local/nope.star"}]}`:          http.StatusBadRequest,
		`{"tiles":[{"kind":"preset","preset":"heart","seconds":99}]}`: http.StatusBadRequest,
		`{"tiles":[{"kind":"video"}]}`:                                http.StatusBadRequest,
	} {
		if rec := do(h, "PUT", "/api/reactions", body, bearer); rec.Code != want {
			t.Errorf("%s: %d, want %d", body, rec.Code, want)
		}
	}
	saved := decode[reactionsView](t, do(h, "PUT", "/api/reactions",
		`{"tiles":[{"kind":"app","app":"`+apps[1].ID+`","label":"Standup","seconds":8},{"kind":"preset","preset":"fire"}]}`, bearer))
	if len(saved.Tiles) != 2 || saved.Tiles[0].ID == "" || saved.Tiles[0].ID == saved.Tiles[1].ID ||
		saved.Tiles[0].Label != "Standup" || saved.Tiles[1].Seconds != defaultReactionSeconds {
		t.Fatalf("saved = %+v", saved.Tiles)
	}
	again := decode[reactionsView](t, do(h, "GET", "/api/reactions", "", bearer))
	if len(again.Tiles) != 2 || again.Tiles[0].App != apps[1].ID {
		t.Fatalf("read back = %+v", again.Tiles)
	}
	// An emptied page stays empty; the defaults don't come back.
	do(h, "PUT", "/api/reactions", `{"tiles":[]}`, bearer)
	if got := decode[reactionsView](t, do(h, "GET", "/api/reactions", "", bearer)); len(got.Tiles) != 0 {
		t.Fatalf("after emptying = %+v", got.Tiles)
	}
}

func TestReactionInterruptsOneDeviceThenPutsBackWhatWasPlaying(t *testing.T) {
	s, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})
	id, token := pair(t, h, "Desk")
	otherID, other := pair(t, h, "Hall")
	next := func(tok string) string {
		t.Helper()
		rec := deviceDo(h, "/api/device/next", tok, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("next: %d %s", rec.Code, rec.Body)
		}
		return rec.Header().Get("X-App-Id")
	}
	trigger := func(tile, device string) int {
		return do(h, "POST", "/api/reactions/trigger", `{"tile":"`+tile+`","device":"`+device+`"}`, bearer).Code
	}
	playing := next(token)

	if code := do(h, "POST", "/api/reactions/trigger", `{"tile":"preset-heart","device":"`+id+`"}`, nil).Code; code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", code)
	}
	if code := trigger("nope", id); code != http.StatusNotFound {
		t.Fatalf("unknown tile: %d", code)
	}
	if code := trigger("preset-heart", "nope"); code != http.StatusNotFound {
		t.Fatalf("unknown device: %d", code)
	}
	if code := trigger("preset-heart", id); code != http.StatusConflict {
		t.Fatalf("device not connected: %d", code)
	}

	// Connected: the device is told to fetch at once and is handed the reaction.
	before := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	otherBefore := decode[deviceEvent](t, deviceDo(h, "/api/device/events", other, nil))
	got := make(chan deviceEvent, 1)
	go func() {
		got <- decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(before.Version), token, nil))
	}()
	waitForWaiting(t, s)
	if code := trigger("preset-heart", id); code != http.StatusNoContent {
		t.Fatalf("trigger: %d", code)
	}
	var ev deviceEvent
	select {
	case ev = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("the device wasn't told about the reaction")
	}
	if ev.Advance == before.Advance {
		t.Fatal("the device wasn't asked to fetch now")
	}
	if app := next(token); app != "builtin/reaction/heart" {
		t.Fatalf("the device was handed %s", app)
	}
	// While it lasts, an early fetch gets the same thing again.
	if app := next(token); app != "builtin/reaction/heart" {
		t.Fatalf("a second fetch got %s", app)
	}
	// The other device isn't interrupted.
	otherNow := decode[deviceEvent](t, deviceDo(h, "/api/device/events", other, nil))
	if otherNow.Advance != otherBefore.Advance {
		t.Fatal("a reaction for one device moved another on")
	}
	_ = otherID

	// Its time is up: the device fetches again and gets back what it was playing.
	s.mu.Lock()
	gen := s.reacting[id].gen
	s.mu.Unlock()
	s.endReaction(id, gen)
	after := decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	if after.Advance == ev.Advance {
		t.Fatal("the device wasn't asked to fetch when the reaction ended")
	}
	if app := next(token); app != playing {
		t.Fatalf("after the reaction: %s, want %s back", app, playing)
	}
	// Then the rotation carries on.
	if app := next(token); app == playing || app == "builtin/reaction/heart" {
		t.Fatalf("the rotation didn't carry on: %s", app)
	}

	// An app can be a reaction too, without moving the rotation on.
	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))
	saved := decode[reactionsView](t, do(h, "PUT", "/api/reactions", `{"tiles":[{"kind":"app","app":"`+apps[0].ID+`","seconds":2}]}`, bearer))
	ev = decode[deviceEvent](t, deviceDo(h, "/api/device/events", token, nil))
	go func() {
		got <- decode[deviceEvent](t, deviceDo(h, "/api/device/events?v="+itoa(ev.Version), token, nil))
	}()
	waitForWaiting(t, s)
	if code := trigger(saved.Tiles[0].ID, id); code != http.StatusNoContent {
		t.Fatalf("app reaction: %d", code)
	}
	<-got
	if app := next(token); app != apps[0].ID {
		t.Fatalf("app reaction showed %s, want %s", app, apps[0].ID)
	}
}
