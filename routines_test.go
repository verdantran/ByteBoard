package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// at builds a time on a known week: 2026-12-14 is a Monday.
func at(day int, hhmm string) time.Time {
	t, _ := time.Parse("15:04", hhmm)
	return time.Date(2026, 12, 13+day, t.Hour(), t.Minute(), 0, 0, time.UTC) // day 0 = Sunday 13th
}

func TestInWindow(t *testing.T) {
	weekdays := []int{1, 2, 3, 4, 5}
	cases := []struct {
		name       string
		now        time.Time
		start, end string
		days       []int
		want       bool
	}{
		{"inside", at(1, "05:30"), "05:00", "06:00", weekdays, true},
		{"start is inclusive", at(1, "05:00"), "05:00", "06:00", weekdays, true},
		{"end is exclusive", at(1, "06:00"), "05:00", "06:00", weekdays, false},
		{"wrong day", at(6, "05:30"), "05:00", "06:00", weekdays, false},
		{"past midnight, evening part", at(5, "23:30"), "23:00", "07:00", []int{5}, true},
		{"past midnight, belongs to the day it started", at(6, "06:30"), "23:00", "07:00", []int{5}, true},
		{"past midnight, not started the day before", at(5, "06:30"), "23:00", "07:00", []int{5}, false},
		{"every day", at(3, "02:00"), "23:00", "07:00", nil, true},
		{"all day", at(2, "13:00"), "00:00", "00:00", []int{2}, true},
	}
	for _, c := range cases {
		if got := inWindow(c.now, c.start, c.end, c.days); got != c.want {
			t.Errorf("%s: inWindow = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPlanBrightness(t *testing.T) {
	dim := 10
	st := Settings{Brightness: 60, QuietHours: QuietHours{Enabled: true, Start: "22:00", End: "07:00", Brightness: 0}}
	morning := Routine{Name: "Commute", Enabled: true, Days: []int{1}, Start: "05:00", End: "06:00", Apps: []string{"a"}}
	cases := []struct {
		now        time.Time
		routines   []Routine
		brightness int
		source     string
	}{
		{at(1, "12:00"), nil, 60, "default"},
		{at(1, "23:00"), nil, 0, "quiet"},
		{at(1, "05:30"), []Routine{morning}, 0, "quiet"}, // a routine without its own brightness keeps quiet hours
	}
	withDim := morning
	withDim.Brightness = &dim
	cases = append(cases, struct {
		now        time.Time
		routines   []Routine
		brightness int
		source     string
	}{at(1, "05:30"), []Routine{withDim}, 10, "Commute"})
	for _, c := range cases {
		p := planAt(c.now, c.routines, st)
		if p.Brightness != c.brightness || p.Source != c.source {
			t.Errorf("%v: brightness %d from %q, want %d from %q", c.now, p.Brightness, p.Source, c.brightness, c.source)
		}
	}
}

func routineServer(t *testing.T, now *time.Time) (*Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"clock.star", "tube.star", "trains.star"} {
		writeFile(t, filepath.Join(dir, f), "")
	}
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(dir, fakeRenderer{}, WithStore(st), WithClock(func() time.Time { return *now }))
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Routes(NewAuth(testPassword))
}

func TestRoutineDrivesRotation(t *testing.T) {
	now := at(1, "12:00")
	s, h := routineServer(t, &now)

	body := `{"name":"Commute","enabled":true,"days":[1,2,3,4,5],"start":"05:00","end":"06:00","apps":["local/tube.star","local/trains.star"],"hideOutside":true}`
	if rec := do(h, "POST", "/api/routines", body, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous create: %d", rec.Code)
	}
	rec := do(h, "POST", "/api/routines", body, bearer)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	rt := decode[Routine](t, rec)
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("create Content-Type = %q", ct)
	}

	// Midday: the routine's apps are hidden, so only the clock plays.
	for i := 0; i < 3; i++ {
		if _, got := execute(t, h); got != "clock.star" {
			t.Fatalf("midday render %d = %s, want clock.star", i, got)
		}
	}
	// 05:30 on a weekday: only the routine's apps, in rotation order.
	now = at(2, "05:30")
	var got []string
	for i := 0; i < 4; i++ {
		_, b := execute(t, h)
		got = append(got, b)
	}
	if strings.Join(got, ",") != "trains.star,tube.star,trains.star,tube.star" {
		t.Fatalf("during routine: %v", got)
	}
	st := decode[statusView](t, do(h, "GET", "/api/status", "", nil))
	if len(st.Schedule.Active) != 1 || st.Schedule.Active[0].Name != "Commute" {
		t.Fatalf("status schedule = %+v", st.Schedule)
	}

	// Saturday 05:30: not a routine day.
	now = at(6, "05:30")
	if _, b := execute(t, h); b != "clock.star" {
		t.Fatalf("weekend = %s", b)
	}

	// Without hideOutside the apps join the normal rotation again.
	upd := strings.Replace(body, `"hideOutside":true`, `"hideOutside":false`, 1)
	if rec := do(h, "PUT", "/api/routines/"+rt.ID, upd, bearer); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		_, b := execute(t, h)
		seen[b] = true
	}
	if len(seen) != 3 {
		t.Fatalf("after update saw %v, want all three apps", seen)
	}

	if rec := do(h, "DELETE", "/api/routines/"+rt.ID, "", bearer); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/routines/"+rt.ID, "", bearer); rec.Code != http.StatusNotFound {
		t.Fatalf("delete again: %d", rec.Code)
	}
	_ = s
}

func TestRoutineWithMissingAppsFallsBack(t *testing.T) {
	now := at(1, "05:30")
	_, h := routineServer(t, &now)
	body := `{"name":"Gone","enabled":true,"days":[1],"start":"05:00","end":"06:00","apps":["local/removed.star"]}`
	if rec := do(h, "POST", "/api/routines", body, bearer); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := executeRec(h); rec.Code != http.StatusOK {
		t.Fatalf("a routine whose apps are all gone must not blank the matrix: %d", rec.Code)
	}
}

func TestRoutineValidation(t *testing.T) {
	now := at(1, "12:00")
	_, h := routineServer(t, &now)
	for _, body := range []string{
		`{"name":"","days":[1],"start":"05:00","end":"06:00","apps":["a"]}`,
		`{"name":"x","days":[],"start":"05:00","end":"06:00","apps":["a"]}`,
		`{"name":"x","days":[7],"start":"05:00","end":"06:00","apps":["a"]}`,
		`{"name":"x","days":[1],"start":"5am","end":"06:00","apps":["a"]}`,
		`{"name":"x","days":[1],"start":"05:00","end":"06:00","apps":[]}`,
		`{"name":"x","days":[1],"start":"05:00","end":"06:00","apps":["a"],"brightness":101}`,
	} {
		if rec := do(h, "POST", "/api/routines", body, bearer); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, rec.Code)
		}
	}
}

func TestBrightnessHeaderAndSettings(t *testing.T) {
	now := at(1, "23:30")
	s, h := routineServer(t, &now)
	rec := executeRec(h)
	if got := rec.Header().Get(brightnessHeader); got != "30" {
		t.Fatalf("default brightness header = %q", got)
	}

	settings := `{"brightness":70,"quietHours":{"enabled":true,"start":"23:00","end":"06:30","brightness":4}}`
	if rec := do(h, "PUT", "/api/settings", settings, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous settings: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/settings", `{"brightness":140,"quietHours":{"start":"23:00","end":"06:30"}}`, bearer); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad brightness: %d", rec.Code)
	}
	if rec := do(h, "PUT", "/api/settings", settings, bearer); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	if rec := executeRec(h); rec.Header().Get(brightnessHeader) != "4" {
		t.Fatalf("quiet hours header = %q", rec.Header().Get(brightnessHeader))
	}
	now = at(2, "09:00")
	if rec := executeRec(h); rec.Header().Get(brightnessHeader) != "70" {
		t.Fatalf("daytime header = %q", rec.Header().Get(brightnessHeader))
	}

	// Settings survive a restart.
	s2, err := NewServer(s.dir, fakeRenderer{}, WithStore(s.store))
	if err != nil {
		t.Fatal(err)
	}
	if s2.settings.Brightness != 70 || s2.settings.QuietHours.Brightness != 4 {
		t.Fatalf("after restart settings = %+v", s2.settings)
	}
}

func TestNextStart(t *testing.T) {
	r := Routine{Enabled: true, Days: []int{1, 3}, Start: "05:00"}
	next, ok := r.nextStart(at(1, "05:30")) // Monday, just after it started
	if !ok || !next.Equal(at(3, "05:00")) {
		t.Fatalf("nextStart = %v %v, want Wednesday 05:00", next, ok)
	}
}

func executeRec(h http.Handler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/apps/execute", nil))
	return rec
}
