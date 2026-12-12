package main

import (
	"net/http"
	"testing"
)

func renders(t *testing.T, h http.Handler, n int) map[string]int {
	t.Helper()
	got := map[string]int{}
	for range n {
		_, name := execute(t, h)
		got[name]++
	}
	return got
}

func TestPlaylists(t *testing.T) {
	now := at(1, "12:00")
	s, h := routineServer(t, &now)

	if rec := do(h, "POST", "/api/playlists", `{"name":"Trains","apps":["local/tube.star"]}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous create: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/playlists", `{"name":"","apps":["local/tube.star"]}`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("nameless: %d", rec.Code)
	}
	rec := do(h, "POST", "/api/playlists", `{"name":"Trains","apps":["local/tube.star","local/trains.star","local/tube.star"]}`, bearer)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	pl := decode[Playlist](t, rec)
	if len(pl.Apps) != 2 {
		t.Fatalf("duplicates kept: %+v", pl)
	}

	// Not chosen yet: everything plays.
	if got := renders(t, h, 6); len(got) != 3 {
		t.Fatalf("all apps = %v", got)
	}
	// Chosen: only its apps, and the matrix is told to move on.
	adv := s.state.Advance
	if rec := do(h, "PUT", "/api/playlists/active", `{"id":"`+pl.ID+`"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("choose: %d %s", rec.Code, rec.Body)
	}
	if s.state.Advance == adv {
		t.Fatal("choosing a playlist didn't advance the matrix")
	}
	if got := renders(t, h, 6); got["clock.star"] != 0 || got["tube.star"] == 0 || got["trains.star"] == 0 {
		t.Fatalf("playlist rotation = %v", got)
	}
	st := decode[statusView](t, do(h, "GET", "/api/status", "", nil))
	if st.Schedule.Playlist != "Trains" {
		t.Fatalf("status playlist = %q", st.Schedule.Playlist)
	}
	if rec := do(h, "PUT", "/api/playlists/active", `{"id":"nope"}`, bearer); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown playlist: %d", rec.Code)
	}

	// A routine running takes over; afterwards the playlist resumes.
	rt := `{"name":"Clock hour","enabled":true,"days":[1],"start":"13:00","end":"14:00","apps":["local/clock.star"]}`
	if rec := do(h, "POST", "/api/routines", rt, bearer); rec.Code != http.StatusCreated {
		t.Fatalf("routine: %d %s", rec.Code, rec.Body)
	}
	now = at(1, "13:30")
	if got := renders(t, h, 3); got["clock.star"] != 3 {
		t.Fatalf("during routine = %v", got)
	}
	now = at(1, "15:00")
	if got := renders(t, h, 4); got["clock.star"] != 0 {
		t.Fatalf("after routine = %v", got)
	}

	// A playlist of apps that don't exist is ignored rather than leaving
	// nothing to show.
	rec = do(h, "PUT", "/api/playlists/"+pl.ID, `{"name":"Trains","apps":["local/gone.star"]}`, bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if got := renders(t, h, 6); len(got) != 3 {
		t.Fatalf("empty playlist rotation = %v", got)
	}

	// Deleting the chosen playlist goes back to all apps, and it survives a
	// restart until then.
	if ps, _ := s.store.Playlists(); ps.Active != pl.ID || len(ps.Playlists) != 1 {
		t.Fatalf("saved = %+v", ps)
	}
	if rec := do(h, "DELETE", "/api/playlists/"+pl.ID, "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if ps := decode[Playlists](t, do(h, "GET", "/api/playlists", "", nil)); ps.Active != "" || len(ps.Playlists) != 0 {
		t.Fatalf("after delete = %+v", ps)
	}
}

func TestRoutinePlaysPlaylist(t *testing.T) {
	now := at(1, "12:00")
	_, h := routineServer(t, &now)
	pl := decode[Playlist](t, do(h, "POST", "/api/playlists", `{"name":"Trains","apps":["local/tube.star"]}`, bearer))

	if rec := do(h, "POST", "/api/routines", `{"name":"R","enabled":true,"days":[1],"start":"05:00","end":"06:00","playlist":"nope"}`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown playlist: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/routines", `{"name":"R","enabled":true,"days":[1],"start":"05:00","end":"06:00"}`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("no apps or playlist: %d", rec.Code)
	}
	rec := do(h, "POST", "/api/routines", `{"name":"Commute","enabled":true,"days":[1],"start":"05:00","end":"06:00","playlist":"`+pl.ID+`","apps":["local/clock.star"]}`, bearer)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rt := decode[Routine](t, rec); rt.Playlist != pl.ID || len(rt.Apps) != 0 {
		t.Fatalf("routine = %+v", rt)
	}

	now = at(1, "05:30")
	if got := renders(t, h, 3); got["tube.star"] != 3 {
		t.Fatalf("routine with playlist = %v", got)
	}
	// Editing the playlist changes what the routine plays.
	do(h, "PUT", "/api/playlists/"+pl.ID, `{"name":"Trains","apps":["local/trains.star"]}`, bearer)
	if got := renders(t, h, 3); got["trains.star"] != 3 {
		t.Fatalf("after editing playlist = %v", got)
	}
	// A playlist a routine uses can't be deleted.
	if rec := do(h, "DELETE", "/api/playlists/"+pl.ID, "", bearer); rec.Code != http.StatusConflict {
		t.Fatalf("delete in use: %d %s", rec.Code, rec.Body)
	}
}

func TestMessage(t *testing.T) {
	now := at(1, "12:00")
	s, h := routineServer(t, &now)
	if rec := do(h, "POST", "/api/message", `{"text":"hi"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	for _, bad := range []string{`{"text":"  "}`, `{"text":"hi","color":"red"}`, `{"text":"` + string(make([]byte, 0)) + `"}`} {
		if rec := do(h, "POST", "/api/message", bad, bearer); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, rec.Code)
		}
	}
	adv := s.state.Advance
	if rec := do(h, "POST", "/api/message", `{"text":"Dinner\n is   ready","color":"#ffb020"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	if s.state.Advance == adv || s.queued == nil || s.queued.Module.ID != messageID {
		t.Fatalf("message not queued: advance %d→%d, queued %+v", adv, s.state.Advance, s.queued)
	}
	if args := s.queued.Module.args; len(args) != 2 || args[0] != "text=Dinner is ready" || args[1] != "color=#ffb020" {
		t.Fatalf("args = %q", args)
	}
	// The message is what the dashboard shows now, and not part of the
	// rotation afterwards.
	if st := decode[statusView](t, do(h, "GET", "/api/status", "", nil)); st.Current == nil || st.Current.Name != "Message" {
		t.Fatalf("current = %+v", st.Current)
	}
	if got := renders(t, h, 6); got["message.star"] != 0 {
		t.Fatalf("message in rotation: %v", got)
	}
}
