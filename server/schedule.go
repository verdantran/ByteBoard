package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Routines put chosen apps on the matrix at chosen times, e.g. tube status
// and train times on weekdays 05:00-06:00. While any routine is active the
// rotation is just the apps of the active routines. Settings hold the matrix
// brightness and quiet hours. Times are in the server's time zone (TZ).

const (
	routinesFn = "routines.json"
	settingsFn = "settings.json"

	maxRoutines       = 50
	maxRoutineApps    = 100
	defaultBrightness = 30
)

type Routine struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Days are time.Weekday values: 0 is Sunday.
	Days  []int    `json:"days"`
	Start string   `json:"start"` // "05:00"
	End   string   `json:"end"`   // "06:00"; before Start means it runs past midnight
	Apps  []string `json:"apps"`
	// Playlist, if set, is a playlist's ID whose apps the routine plays in
	// place of Apps, following any edits to the playlist.
	Playlist string `json:"playlist,omitempty"`
	// HideOutside keeps the routine's apps out of the normal rotation, so
	// they only appear while the routine runs.
	HideOutside bool `json:"hideOutside"`
	// Brightness, if set, overrides the matrix brightness while it runs.
	Brightness *int `json:"brightness,omitempty"`
}

type QuietHours struct {
	Enabled    bool   `json:"enabled"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Brightness int    `json:"brightness"` // 0 turns the matrix off
	// PerDay uses Days in place of Start and End, so each day of the week
	// can have its own times or none.
	PerDay bool `json:"perDay"`
	// Days is empty or has seven entries, indexed by time.Weekday (0 is
	// Sunday). It is kept while PerDay is off, so switching back finds it.
	Days []QuietDay `json:"days,omitempty"`
}

// QuietDay is the quiet hours that start on one day of the week. Like a
// routine's, a window that ends before it starts runs into the next day.
type QuietDay struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

func (q QuietHours) activeAt(now time.Time) bool {
	if !q.Enabled {
		return false
	}
	if !q.PerDay {
		return inWindow(now, q.Start, q.End, nil)
	}
	for d, day := range q.Days {
		if day.Enabled && inWindow(now, day.Start, day.End, []int{d}) {
			return true
		}
	}
	return false
}

type Settings struct {
	Brightness int        `json:"brightness"` // 0-100, a share of the panel's safe maximum
	QuietHours QuietHours `json:"quietHours"`
	Display    Display    `json:"display"`
}

// Display is how the matrix plays images. The firmware receives it over the
// device event channel and keeps a copy, so it applies after a restart too.
type Display struct {
	// DwellSeconds is the least time an app stays on the matrix. The device
	// asks for the next app once this has passed and the app has played
	// through at least once.
	DwellSeconds int `json:"dwellSeconds"`
	// MaxHoldSeconds cuts off an animation that is still on its first loop
	// after this long, so one long file can't hold the matrix.
	MaxHoldSeconds int `json:"maxHoldSeconds"`
	// Transition is "random", "none" or one of transitionStyles.
	Transition   string `json:"transition"`
	TransitionMs int    `json:"transitionMs"`
	// Splash is the animation the matrix plays while it starts up: one of
	// splashStyles or "random". The matrix keeps it, so it applies from the
	// next boot, and plays a preview when it changes.
	Splash string `json:"splash"`
	// IdleWhenDark stops the matrix asking for images, and the server
	// rendering them, while its panel shows nothing: brightness 0 or turned
	// off from a button.
	IdleWhenDark bool `json:"idleWhenDark"`
}

var (
	transitionStyles = []string{"crossfade", "push", "slide", "dissolve"}
	splashStyles     = []string{"plasma", "greyscale", "ripples", "starfield", "fire"}
)

func defaultDisplay() Display {
	return Display{DwellSeconds: 10, MaxHoldSeconds: 60, Transition: "random", TransitionMs: 500, Splash: "plasma"}
}

func defaultSettings() Settings {
	return Settings{
		Brightness: defaultBrightness,
		QuietHours: QuietHours{Start: "23:00", End: "07:00", Brightness: 5},
		Display:    defaultDisplay(),
	}
}

func (d Display) validate() error {
	if d.DwellSeconds < 3 || d.DwellSeconds > 600 {
		return errors.New("Time per app must be between 3 and 600 seconds.")
	}
	if d.MaxHoldSeconds < 10 || d.MaxHoldSeconds > 900 {
		return errors.New("Max animation time must be between 10 and 900 seconds.")
	}
	if d.MaxHoldSeconds < d.DwellSeconds {
		return errors.New("Max animation time can't be shorter than time per app.")
	}
	if d.Transition != "random" && d.Transition != "none" && !slices.Contains(transitionStyles, d.Transition) {
		return errors.New("Invalid transition style.")
	}
	if d.TransitionMs < 0 || d.TransitionMs > 3000 {
		return errors.New("Transition duration must be between 0 and 3000 ms.")
	}
	if d.Splash != "random" && !slices.Contains(splashStyles, d.Splash) {
		return errors.New("Invalid start-up animation.")
	}
	return nil
}

// minutes parses "HH:MM" into minutes after midnight.
func minutes(hhmm string) (int, error) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil || len(hhmm) != 5 {
		return 0, fmt.Errorf("%q must be in HH:MM format (like 07:30)", hhmm)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// inWindow reports whether now falls in start-end on one of days (nil means
// every day). A window that ends before it starts runs past midnight and
// belongs to the day it starts on. Equal start and end means all day.
func inWindow(now time.Time, start, end string, days []int) bool {
	s, err1 := minutes(start)
	e, err2 := minutes(end)
	if err1 != nil || err2 != nil {
		return false
	}
	on := func(d time.Weekday) bool { return days == nil || slices.Contains(days, int(d)) }
	m := now.Hour()*60 + now.Minute()
	today, yesterday := now.Weekday(), (now.Weekday()+6)%7
	switch {
	case s == e:
		return on(today)
	case s < e:
		return on(today) && m >= s && m < e
	default:
		return (on(today) && m >= s) || (on(yesterday) && m < e)
	}
}

func (r Routine) activeAt(now time.Time) bool {
	return r.Enabled && len(r.Days) > 0 && inWindow(now, r.Start, r.End, r.Days)
}

func (r *Routine) validate() error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 60 {
		return errors.New("Enter a schedule name (up to 60 characters).")
	}
	if len(r.Days) == 0 {
		return errors.New("Choose at least one day.")
	}
	slices.Sort(r.Days)
	r.Days = slices.Compact(r.Days)
	for _, d := range r.Days {
		if d < 0 || d > 6 {
			return errors.New("Days must be 0 (Sunday) to 6 (Saturday).")
		}
	}
	if _, err := minutes(r.Start); err != nil {
		return fmt.Errorf("Start: %w", err)
	}
	if _, err := minutes(r.End); err != nil {
		return fmt.Errorf("End: %w", err)
	}
	if r.Playlist != "" {
		r.Apps = nil // the playlist's apps are used
	} else if len(r.Apps) == 0 {
		return errors.New("Select at least one app or a playlist.")
	}
	if len(r.Apps) > maxRoutineApps {
		return fmt.Errorf("A schedule can have up to %d apps.", maxRoutineApps)
	}
	for _, id := range r.Apps {
		if id == "" || len(id) > 300 {
			return errors.New("Invalid app ID.")
		}
	}
	r.Apps = slices.Compact(r.Apps)
	if r.Brightness != nil && (*r.Brightness < 0 || *r.Brightness > 100) {
		return errors.New("Brightness must be between 0 and 100.")
	}
	return nil
}

func (st *Settings) validate() error {
	if st.Brightness < 0 || st.Brightness > 100 || st.QuietHours.Brightness < 0 || st.QuietHours.Brightness > 100 {
		return errors.New("Brightness must be between 0 and 100.")
	}
	if _, err := minutes(st.QuietHours.Start); err != nil {
		return fmt.Errorf("Quiet hours start: %w", err)
	}
	if _, err := minutes(st.QuietHours.End); err != nil {
		return fmt.Errorf("Quiet hours end: %w", err)
	}
	days := st.QuietHours.Days
	if len(days) != 0 && len(days) != 7 || st.QuietHours.PerDay && len(days) != 7 {
		return errors.New("Quiet hours per day need all seven days, Sunday first.")
	}
	for d, day := range days {
		if _, err := minutes(day.Start); err != nil {
			return fmt.Errorf("Quiet hours start on %s: %w", time.Weekday(d), err)
		}
		if _, err := minutes(day.End); err != nil {
			return fmt.Errorf("Quiet hours end on %s: %w", time.Weekday(d), err)
		}
	}
	return st.Display.validate()
}

func newRoutineID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Plan is what the schedule says right now.
type Plan struct {
	Active     []Routine
	Quiet      bool
	Brightness int
	// Source says where Brightness came from: "default", "quiet" or the
	// name of the routine that set it.
	Source string
	// Override is set when a button's choice replaced the schedule's
	// brightness: "button" or "night".
	Override string
}

func planAt(now time.Time, routines []Routine, st Settings) Plan {
	p := Plan{Brightness: st.Brightness, Source: "default"}
	for _, r := range routines {
		if r.activeAt(now) {
			p.Active = append(p.Active, r)
		}
	}
	if st.QuietHours.activeAt(now) {
		p.Quiet = true
		p.Brightness, p.Source = st.QuietHours.Brightness, "quiet"
	}
	// A routine that sets its own brightness wins, even in quiet hours: it
	// was set up for exactly that time.
	for _, r := range p.Active {
		if r.Brightness != nil {
			p.Brightness, p.Source = *r.Brightness, r.Name
			break
		}
	}
	return p
}

// eligible returns which apps may play now: the active routines' apps while
// any routine runs (as long as one of them exists), otherwise every app
// except those kept for their routines.
func (p Plan) eligible(routines []Routine, exists func(string) bool) func(id string) bool {
	if len(p.Active) > 0 {
		on := map[string]bool{}
		for _, r := range p.Active {
			for _, id := range r.Apps {
				if exists(id) {
					on[id] = true
				}
			}
		}
		if len(on) > 0 {
			return func(id string) bool { return on[id] }
		}
	}
	hidden := map[string]bool{}
	for _, r := range routines {
		if r.Enabled && r.HideOutside {
			for _, id := range r.Apps {
				hidden[id] = true
			}
		}
	}
	return func(id string) bool { return !hidden[id] }
}

// nextStart is when a routine next begins after now, within a week.
func (r Routine) nextStart(now time.Time) (time.Time, bool) {
	s, err := minutes(r.Start)
	if err != nil || !r.Enabled || len(r.Days) == 0 {
		return time.Time{}, false
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for i := 0; i <= 7; i++ {
		d := day.AddDate(0, 0, i)
		at := d.Add(time.Duration(s) * time.Minute)
		if at.After(now) && slices.Contains(r.Days, int(d.Weekday())) {
			return at, true
		}
	}
	return time.Time{}, false
}

// --- persistence

func (s *Store) Routines() ([]Routine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rs []Routine
	return rs, s.readJSON(routinesFn, &rs)
}

func (s *Store) SaveRoutines(rs []Routine) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(routinesFn, rs)
}

func (s *Store) Settings() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := defaultSettings()
	return st, s.readJSON(settingsFn, &st)
}

func (s *Store) SaveSettings(st Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSON(settingsFn, st)
}
