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
}

type Settings struct {
	Brightness int        `json:"brightness"` // 0-100, a share of the panel's safe maximum
	QuietHours QuietHours `json:"quietHours"`
}

func defaultSettings() Settings {
	return Settings{
		Brightness: defaultBrightness,
		QuietHours: QuietHours{Start: "23:00", End: "07:00", Brightness: 5},
	}
}

// minutes parses "HH:MM" into minutes after midnight.
func minutes(hhmm string) (int, error) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil || len(hhmm) != 5 {
		return 0, fmt.Errorf("%q is not a time like 07:30", hhmm)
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
		return errors.New("Give the routine a name of up to 60 characters.")
	}
	if len(r.Days) == 0 {
		return errors.New("Pick at least one day.")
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
	if len(r.Apps) == 0 {
		return errors.New("Pick at least one app.")
	}
	if len(r.Apps) > maxRoutineApps {
		return fmt.Errorf("A routine can have up to %d apps.", maxRoutineApps)
	}
	for _, id := range r.Apps {
		if id == "" || len(id) > 300 {
			return errors.New("Invalid app id.")
		}
	}
	r.Apps = slices.Compact(r.Apps)
	if r.Brightness != nil && (*r.Brightness < 0 || *r.Brightness > 100) {
		return errors.New("Brightness must be 0 to 100.")
	}
	return nil
}

func (st *Settings) validate() error {
	if st.Brightness < 0 || st.Brightness > 100 || st.QuietHours.Brightness < 0 || st.QuietHours.Brightness > 100 {
		return errors.New("Brightness must be 0 to 100.")
	}
	if _, err := minutes(st.QuietHours.Start); err != nil {
		return fmt.Errorf("Quiet hours start: %w", err)
	}
	if _, err := minutes(st.QuietHours.End); err != nil {
		return fmt.Errorf("Quiet hours end: %w", err)
	}
	return nil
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
}

func planAt(now time.Time, routines []Routine, st Settings) Plan {
	p := Plan{Brightness: st.Brightness, Source: "default"}
	for _, r := range routines {
		if r.activeAt(now) {
			p.Active = append(p.Active, r)
		}
	}
	if st.QuietHours.Enabled && inWindow(now, st.QuietHours.Start, st.QuietHours.End, nil) {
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
