package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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

func TestAppTakenOutOfRotation(t *testing.T) {
	now := at(1, "12:00")
	s, h := routineServer(t, &now)
	put := func(id, body string, headers map[string]string) int {
		return do(h, "PUT", "/api/apps/rotation?id="+id, body, headers).Code
	}
	if code := put("local/tube.star", `{"on":false}`, nil); code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", code)
	}
	if code := put("local/nope.star", `{"on":false}`, bearer); code != http.StatusNotFound {
		t.Fatalf("unknown app: %d", code)
	}
	if code := put("local/tube.star", `{}`, bearer); code != http.StatusBadRequest {
		t.Fatalf("no value: %d", code)
	}
	if code := put("local/tube.star", `{"on":false}`, bearer); code != http.StatusNoContent {
		t.Fatalf("take out: %d", code)
	}
	// It no longer comes up, but is still installed and listed as out.
	if got := renders(t, h, 6); len(got) != 2 || got["Tube"] != 0 {
		t.Fatalf("after taking out = %v", got)
	}
	apps := decode[[]appView](t, do(h, "GET", "/api/apps", "", nil))
	if len(apps) != 3 {
		t.Fatalf("apps = %d, want all 3 still installed", len(apps))
	}
	for _, a := range apps {
		if a.Off != (a.ID == "local/tube.star") {
			t.Errorf("%s off = %v", a.ID, a.Off)
		}
	}
	if st := decode[statusView](t, do(h, "GET", "/api/status", "", nil)); st.InRotation != 2 {
		t.Fatalf("inRotation = %d", st.InRotation)
	}
	// A playlist doesn't bring it back.
	pl := decode[Playlist](t, do(h, "POST", "/api/playlists", `{"name":"Trains","apps":["local/tube.star","local/trains.star"]}`, bearer))
	do(h, "PUT", "/api/playlists/active", `{"id":"`+pl.ID+`"}`, bearer)
	if got := renders(t, h, 4); len(got) != 1 || got["Tube"] != 0 {
		t.Fatalf("playlist with an app taken out = %v", got)
	}
	do(h, "PUT", "/api/playlists/active", `{"id":""}`, bearer)
	// It can still be shown on request.
	if rec := do(h, "POST", "/api/apps/show?id=local/tube.star", "", bearer); rec.Code != http.StatusOK {
		t.Fatalf("show: %d %s", rec.Code, rec.Body)
	}
	// The choice survives a restart.
	s2, err := NewServer(s.dir, s.renderer, WithStore(s.store))
	if err != nil || !s2.off["local/tube.star"] {
		t.Fatal("forgotten after a restart")
	}
	// And back in.
	if code := put("local/tube.star", `{"on":true}`, bearer); code != http.StatusNoContent {
		t.Fatalf("put back: %d", code)
	}
	if got := renders(t, h, 6); len(got) != 3 {
		t.Fatalf("after putting back = %v", got)
	}
}

func TestShuffleGivesEveryAppATurn(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star", "d.star", "e.star"})
	if rec := do(h, "PUT", "/api/playlists/all", `{"shuffle":true}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous shuffle: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/playlists/all", `{"shuffle":true}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("shuffle all: %d %s", rec.Code, rec.Body)
	}
	if !decode[Playlists](t, do(h, "GET", "/api/playlists", "", nil)).ShuffleAll {
		t.Fatal("shuffle isn't reported")
	}

	// Three times round: each round holds every app once, what plays is
	// what "up next" said, nothing plays twice running, and the order isn't
	// the library's every time.
	var rounds [][]string
	last := ""
	for range 3 {
		var round []string
		for range 5 {
			next := decode[statusView](t, do(h, "GET", "/api/status", "", nil)).Next
			_, got := execute(t, h)
			if len(next) == 0 || !strings.HasSuffix(next[0].ID, got) {
				t.Fatalf("up next said %+v, played %s", next, got)
			}
			if got == last {
				t.Fatalf("%s played twice running", got)
			}
			last = got
			round = append(round, got)
		}
		sorted := slices.Sorted(slices.Values(round))
		if !slices.Equal(sorted, []string{"a.star", "b.star", "c.star", "d.star", "e.star"}) {
			t.Fatalf("a round was %v", round)
		}
		rounds = append(rounds, round)
	}
	inOrder := []string{"a.star", "b.star", "c.star", "d.star", "e.star"}
	if slices.Equal(rounds[0], inOrder) && slices.Equal(rounds[1], inOrder) && slices.Equal(rounds[2], inOrder) {
		t.Fatal("three rounds in the library's order: not shuffled")
	}

	// Off again: back to the library's order from wherever it is.
	do(h, "PUT", "/api/playlists/all", `{"shuffle":false}`, bearer)
	_, first := execute(t, h)
	_, second := execute(t, h)
	if i := slices.Index(inOrder, first); second != inOrder[(i+1)%5] {
		t.Fatalf("in order again, but %s was followed by %s", first, second)
	}
}

func TestPlaylistShuffleIsItsOwn(t *testing.T) {
	_, h, _ := storeServer(t, []string{"a.star", "b.star", "c.star"})
	rec := do(h, "POST", "/api/playlists", `{"name":"Mix","apps":["local/a.star","local/b.star"],"shuffle":true}`, bearer)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	p := decode[Playlist](t, rec)
	if !p.Shuffle {
		t.Fatal("shuffle wasn't kept")
	}
	if rec := do(h, "PUT", "/api/playlists/active", `{"id":"`+p.ID+`"}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("choose: %d", rec.Code)
	}
	seen := map[string]int{}
	for range 8 {
		_, got := execute(t, h)
		seen[got]++
	}
	if seen["a.star"] != 4 || seen["b.star"] != 4 || seen["c.star"] != 0 {
		t.Fatalf("shuffled playlist played %v", seen)
	}
}

// tickingRenderer draws something different every time, as a clock does.
type tickingRenderer struct{ n *atomic.Int64 }

func (r tickingRenderer) Schema(context.Context, Module) (json.RawMessage, error) {
	return json.RawMessage(`{"version":"1","schema":[]}`), nil
}

func (r tickingRenderer) Render(_ context.Context, m Module) ([]byte, error) {
	return fmt.Appendf(nil, "%s #%d", filepath.Base(m.StarFilePath), r.n.Add(1)), nil
}

func TestPausedAppIsRenderedAfresh(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "clock.star"), "")
	writeFile(t, filepath.Join(dir, "other.star"), "")
	s, err := NewServer(dir, tickingRenderer{new(atomic.Int64)})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Routes(NewAuth(testPassword))

	_, first := execute(t, h)
	if rec := do(h, "PUT", "/api/playback", `{"paused":true}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body)
	}
	_, second := execute(t, h)
	_, third := execute(t, h)
	if !strings.HasPrefix(second, "clock.star") || !strings.HasPrefix(third, "clock.star") {
		t.Fatalf("paused on %q, then showed %q and %q", first, second, third)
	}
	if second == first || third == second {
		t.Fatalf("paused app wasn't rendered again: %q, %q, %q", first, second, third)
	}
	if rec := do(h, "PUT", "/api/playback", `{"paused":false}`, bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("play: %d", rec.Code)
	}
	if _, next := execute(t, h); !strings.HasPrefix(next, "other.star") {
		t.Fatalf("after play it showed %q", next)
	}
}
