package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"
)

var (
	errNoModules = errors.New("no apps available to run")
	errNotFound  = errors.New("App not found.")
)

const previewTTL = time.Minute

// Frame is the most recent image sent to the matrix.
type Frame struct {
	Module Module
	Image  []byte
	At     time.Time
	Took   time.Duration
}

type cachedImage struct {
	img []byte
	at  time.Time
}

// Server rotates through the discovered modules, rendering one per request.
type Server struct {
	dir           string
	renderer      Renderer
	store         *Store  // nil: installing apps and saving config are unavailable
	github        *GitHub // nil: installing from GitHub is unavailable
	renderTimeout time.Duration

	renderMu sync.Mutex    // one rotation render at a time keeps the rotation in order
	patience time.Duration // how long RenderNext waits for a slow app; see late.go

	mu         sync.Mutex
	modules    []Module
	failed     []FailedModule
	index      int
	generation int // bumped on rescan, so a render that straddles one is discarded
	current    *Frame
	previews   map[string]cachedImage // module ID -> recent preview
	repoPrev   map[string]cachedImage // commit/dir -> preview of an app not yet installed
	manifests  map[string]manifestView
	traits     map[string]appTraits
	catalogs   map[string]*catalogBuild
	schemas    map[string]json.RawMessage
	trees      map[string]treeListing // repository listings per commit
	routines   []Routine
	playlists  Playlists
	// Apps taken out of the rotation (rotation.go): still installed, still
	// shown on request, but never coming up by themselves.
	off      map[string]bool
	settings Settings
	now      func() time.Time

	// Paired devices and the control channel (devices.go).
	devices         []Device
	deviceStatus    map[string]deviceStatus
	state           DeviceState   // last published
	stateChanged    chan struct{} // closed and replaced on every change
	advance         int64
	queued          *Frame            // rendered by skip/show for every board; see boards.go
	deviceQueued    map[string]*Frame // device ID -> the frame for its next fetch
	deviceAllowHTTP bool
	tls             *TLSInfo // nil: HTTPS is off

	// Buttons (buttons.go).
	paused         bool                    // the rotation is held on the current app
	pausedByButton bool                    // that pause came from a device's button, not the dashboard
	previous       string                  // the app shown before the current one
	override       *brightnessOverride     // a brightness chosen from a button
	deviceRev      int64                   // bumped when one device's own state changes
	wake           map[string]int64        // device ID -> times the dashboard woke its panel
	lastPress      map[string]time.Time    // device ID -> its last button press
	pendingWifi    map[string]*pendingWifi // device ID -> a WiFi code waiting to be collected

	// Reactions (reactions.go).
	reacting      map[string]*activeReaction // device ID -> the reaction on its panel
	reactionGen   int64
	deviceAdvance map[string]int64  // device ID -> added to the "advance" it is sent
	lastServed    map[string]*Frame // device ID -> the rotation's frame it last fetched

	late []*lateRender // renders nobody waited for (late.go), oldest first

	// Ready-made clips of slow apps (clips.go). clipMu may be taken while
	// holding mu, never the other way round.
	clipMu     sync.Mutex
	clips      map[string]*keptClip // by clipKey
	clipKeys   map[string]bool      // the installed apps that may have one
	clipSem    chan struct{}        // one is drawn at a time
	slowRender time.Duration

	// Firmware updates (firmware.go).
	firmware      *Firmware             // the stored image's details, or nil
	firmwareImage []byte                // the image itself
	snoozed       map[string]time.Time  // device ID -> when its update prompt comes back
	install       map[string]installAsk // device ID -> the install asked for, if any
	autoInstall   autoInstall           // installing updates at a set time
	tried         map[string]string     // device ID -> the version it has downloaded
	releases      releaseState          // the checks for releases on GitHub (releases.go)
	releaseMu     sync.Mutex            // one check at a time
	firmwareRepo  string                // owner/repo whose releases are fetched

	// Shuffle (nextShuffledLocked).
	upNext []string        // the apps drawn to play next, in order
	pick   func(n int) int // a random number below n

	previewSem chan struct{} // limits concurrent preview renders

	// The legacy endpoint needs no sign-in, so it renders at most once per
	// executeGap; a caller that asks sooner gets the current frame again.
	executeGap time.Duration
	executedAt time.Time
	installMu  sync.Mutex // one install, update, upload or removal at a time

	auth *Auth
}

type Option func(*Server)

func WithStore(st *Store) Option               { return func(s *Server) { s.store = st } }
func WithGitHub(g *GitHub) Option              { return func(s *Server) { s.github = g } }
func WithRenderTimeout(d time.Duration) Option { return func(s *Server) { s.renderTimeout = d } }
func WithClock(now func() time.Time) Option    { return func(s *Server) { s.now = now } }

// WithFirmwareRepo sets the GitHub repository firmware releases come from.
func WithFirmwareRepo(repo string) Option { return func(s *Server) { s.firmwareRepo = repo } }

func WithTLS(info TLSInfo) Option           { return func(s *Server) { s.tls = &info } }
func WithExecuteGap(d time.Duration) Option { return func(s *Server) { s.executeGap = d } }

// WithDeviceAllowHTTP lets devices use plain HTTP, e.g. behind a reverse
// proxy that terminates TLS. Without it device endpoints need HTTPS.
func WithDeviceAllowHTTP(allow bool) Option { return func(s *Server) { s.deviceAllowHTTP = allow } }

func NewServer(dir string, r Renderer, opts ...Option) (*Server, error) {
	s := &Server{
		dir:        dir,
		renderer:   r,
		previews:   map[string]cachedImage{},
		repoPrev:   map[string]cachedImage{},
		schemas:    map[string]json.RawMessage{},
		trees:      map[string]treeListing{},
		manifests:  map[string]manifestView{},
		traits:     map[string]appTraits{},
		catalogs:   map[string]*catalogBuild{},
		previewSem: make(chan struct{}, 2),
		auth:       NewAuth(""),
		settings:   defaultSettings(),
		now:        time.Now,
		patience:   renderPatience,
		clips:      map[string]*keptClip{},
		clipSem:    make(chan struct{}, 1),
		slowRender: slowRender,

		deviceStatus:  map[string]deviceStatus{},
		stateChanged:  make(chan struct{}),
		wake:          map[string]int64{},
		lastPress:     map[string]time.Time{},
		pendingWifi:   map[string]*pendingWifi{},
		reacting:      map[string]*activeReaction{},
		deviceAdvance: map[string]int64{},
		deviceQueued:  map[string]*Frame{},
		snoozed:       map[string]time.Time{},
		install:       map[string]installAsk{},
		autoInstall:   autoInstall{Time: defaultAutoInstall},
		tried:         map[string]string{},
		firmwareRepo:  defaultFirmwareRepo,
		pick:          rand.IntN,
		lastServed:    map[string]*Frame{},
	}
	for _, o := range opts {
		o(s)
	}
	if s.store != nil {
		if rs, err := s.store.Routines(); err != nil {
			slog.Error("reading routines", "err", err)
		} else {
			s.routines = rs
		}
		if ps, err := s.store.Playlists(); err != nil {
			slog.Error("reading playlists", "err", err)
		} else {
			s.playlists = ps
		}
		s.off = s.loadOff()
		if st, err := s.store.Settings(); err != nil {
			slog.Error("reading settings", "err", err)
		} else {
			s.settings = st
		}
		if ds, err := s.store.Devices(); err != nil {
			slog.Error("reading devices", "err", err)
		} else {
			s.devices = ds
		}
		s.loadFirmware()
	}
	if err := s.Rescan(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) roots() []ModuleRoot {
	roots := []ModuleRoot{{Label: "local", Dir: s.dir, Source: "local"}}
	if s.store != nil {
		roots = append(roots, s.store.Roots()...)
	}
	return roots
}

// Rescan rediscovers modules and clears the failed list.
func (s *Server) Rescan() error {
	var overrides map[string]json.RawMessage
	if s.store != nil {
		var err error
		if overrides, err = s.store.Overrides(); err != nil {
			slog.Error("reading saved config", "err", err)
		}
	}
	modules, err := FindModulesIn(s.roots(), overrides)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.modules = modules
	s.failed = nil
	s.index = 0
	s.generation++
	s.previews = map[string]cachedImage{}
	s.schemas = map[string]json.RawMessage{}
	s.syncClips(modules)
	slog.Info("star_modules scanned", "dir", s.dir, "modules", len(modules))
	return nil
}

func (s *Server) render(ctx context.Context, m Module) ([]byte, time.Duration, error) {
	key, start := clipKey(m), time.Now()
	img, err := s.renderer.Render(ctx, m)
	took := time.Since(start)
	if err == nil && len(img) > maxFrameBytes {
		err = fmt.Errorf("its picture is %d KB, and a matrix can take %d KB at most. A shorter animation or fewer frames would make it smaller", (len(img)+1023)/1024, maxFrameBytes/1024)
	}
	if err != nil {
		return nil, took, err
	}
	s.keepClip(key, img, took)
	return img, took, nil
}

// renderTurn renders the next module in the rotation. A module that fails is
// moved to the failed list and the next one is tried, until one succeeds or
// none are left.
//
// While playback is paused it stays on the current app instead of moving
// on, but renders it afresh, so a clock paused on keeps the time.
func (s *Server) renderTurn(ctx context.Context) (Module, []byte, error) {
	s.mu.Lock()
	cur, paused := s.current, s.paused
	s.mu.Unlock()
	if !paused || cur == nil {
		return s.renderNextNow(ctx)
	}
	s.renderMu.Lock()
	defer s.renderMu.Unlock()
	// The app as it is now: its settings may have changed since. Something
	// that isn't in the library (a message) just stays as it was.
	m, inRotation, gen, ok := s.lookup(cur.Module.ID)
	if !ok || !inRotation {
		return cur.Module, cur.Image, nil
	}
	img, took, err := s.renderToShow(ctx, m)
	if ctx.Err() != nil {
		return Module{}, nil, ctx.Err()
	}
	if err != nil {
		slog.Warn("couldn't refresh the paused app; keeping its last picture", "module", m.ID, "err", err)
		return cur.Module, cur.Image, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen == s.generation && s.paused {
		s.setCurrent(m, img, took)
	}
	return m, img, nil
}

// renderNextNow moves on to the next app whether or not playback is paused:
// a skip still works, and the pause then holds the app skipped to.
func (s *Server) renderNextNow(ctx context.Context) (Module, []byte, error) {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	for {
		s.mu.Lock()
		idx := s.nextEligibleLocked(0)
		if idx < 0 {
			s.mu.Unlock()
			return Module{}, nil, errNoModules
		}
		m, gen := s.modules[idx], s.generation
		s.mu.Unlock()

		img, took, err := s.renderToShow(ctx, m)

		// The caller went away: not the module's fault, so don't mark it failed.
		if ctx.Err() != nil {
			return Module{}, nil, ctx.Err()
		}

		s.mu.Lock()
		if gen != s.generation {
			// A rescan replaced the list mid-render; start over on the new one.
			s.mu.Unlock()
			continue
		}
		if err == nil {
			s.playedLocked(idx, m.ID)
			s.setCurrent(m, img, took)
			s.mu.Unlock()
			return m, img, nil
		}
		s.failLocked(idx, m, err)
		s.mu.Unlock()
	}
}

// eligibleLocked says which apps the schedule lets play right now.
// Caller holds s.mu.
func (s *Server) eligibleLocked() (Plan, func(string) bool) {
	plan, ok, _ := s.rotationLocked()
	return plan, ok
}

// rotationLocked is eligibleLocked plus whether what is playing (a routine's
// playlist, the chosen playlist, or all apps) is set to shuffle.
func (s *Server) rotationLocked() (Plan, func(string) bool, bool) {
	plan := s.planLocked()
	// An app taken out of the rotation is, for this purpose, not there: no
	// routine or playlist brings it up.
	exists := map[string]bool{}
	for _, m := range s.modules {
		if !s.off[m.ID] {
			exists[m.ID] = true
		}
	}
	scheduled := plan.eligible(s.routinesLocked(), func(id string) bool { return exists[id] })
	ok := func(id string) bool { return exists[id] && scheduled(id) }
	// A running routine decides; otherwise the chosen playlist narrows the
	// rotation, if any of its apps can play.
	for _, r := range plan.Active {
		if slices.ContainsFunc(r.Apps, func(id string) bool { return exists[id] }) {
			shuffle := slices.ContainsFunc(plan.Active, func(r Routine) bool {
				return slices.ContainsFunc(s.playlists.Playlists, func(p Playlist) bool { return p.ID == r.Playlist && p.Shuffle })
			})
			return plan, ok, shuffle
		}
	}
	if apps := s.playlistAppsLocked(); apps != nil {
		in := map[string]bool{}
		for _, id := range apps {
			if exists[id] && ok(id) {
				in[id] = true
			}
		}
		if len(in) > 0 {
			return plan, func(id string) bool { return in[id] }, s.activePlaylistLocked().Shuffle
		}
	}
	return plan, ok, s.playlists.ShuffleAll
}

// nextEligibleLocked is the index of the skip-th app, counting from s.index,
// that the schedule lets play now, or -1. Caller holds s.mu.
func (s *Server) nextEligibleLocked(skip int) int {
	if len(s.modules) == 0 {
		return -1
	}
	if s.index >= len(s.modules) {
		s.index = 0
	}
	_, ok, shuffle := s.rotationLocked()
	if shuffle {
		return s.nextShuffledLocked(skip, ok)
	}
	s.upNext = nil // nothing is drawn ahead when playing in order
	for k := 0; k < len(s.modules); k++ {
		i := (s.index + k) % len(s.modules)
		if ok(s.modules[i].ID) {
			if skip == 0 {
				return i
			}
			skip--
		}
	}
	return -1
}

// nextShuffledLocked is nextEligibleLocked when what is playing is
// shuffled. The apps to come are drawn at random and kept in s.upNext, so
// "up next" on the dashboard is what will play. They are drawn a round at a
// time, each round holding every app once. Caller holds s.mu.
func (s *Server) nextShuffledLocked(skip int, ok func(string) bool) int {
	var can []string
	for _, m := range s.modules {
		if ok(m.ID) {
			can = append(can, m.ID)
		}
	}
	if skip >= len(can) {
		return -1
	}
	// What was drawn before may no longer be playable.
	s.upNext = slices.DeleteFunc(s.upNext, func(id string) bool { return !slices.Contains(can, id) })
	for len(s.upNext) <= skip {
		// Another time round: every app once, in a fresh random order, not
		// starting with the app that would come just before it.
		round := slices.Clone(can)
		for i := len(round) - 1; i > 0; i-- {
			j := s.pick(i + 1)
			round[i], round[j] = round[j], round[i]
		}
		before := ""
		if n := len(s.upNext); n > 0 {
			before = s.upNext[n-1]
		} else if s.current != nil {
			before = s.current.Module.ID
		}
		if len(round) > 1 && round[0] == before {
			round[0], round[1] = round[1], round[0]
		}
		s.upNext = append(s.upNext, round...)
	}
	return s.indexOf(s.upNext[skip])
}

// playedLocked notes that the app at idx was just shown, so the rotation
// moves past it. Caller holds s.mu.
func (s *Server) playedLocked(idx int, id string) {
	s.index = (idx + 1) % len(s.modules)
	// Its turn in this round is used, whether it came up or was asked for.
	if i := slices.Index(s.upNext, id); i >= 0 {
		s.upNext = slices.Delete(s.upNext, i, i+1)
	}
}

// failLocked moves the module at idx to the failed list. s.index then points
// at the module after it. Caller holds s.mu.
func (s *Server) failLocked(idx int, m Module, err error) {
	slog.Warn("module failed, removing from rotation", "module", m.ID, "err", err)
	s.modules = append(s.modules[:idx:idx], s.modules[idx+1:]...)
	s.failed = append(s.failed, FailedModule{Module: m, Error: err.Error(), Attempts: 1, NextRetry: s.now().Add(retryDelay(1))})
	if idx < s.index {
		s.index--
	}
}

// retryDelay is how long to wait before trying a failed app again: 5
// minutes, then 15, 45, about 2 hours, then every 6 hours. Most failures are
// a service being down or a network blip, which pass.
func retryDelay(attempts int) time.Duration {
	d := 5 * time.Minute
	for i := 1; i < attempts && d < maxRetryDelay; i++ {
		d *= 3
	}
	return min(d, maxRetryDelay)
}

const maxRetryDelay = 6 * time.Hour

// RetryFailed renders the failed apps that are due another try. One that
// renders goes back into the rotation, at the end; one that fails waits
// longer. It returns how many came back.
func (s *Server) RetryFailed(ctx context.Context) int {
	s.mu.Lock()
	now, gen := s.now(), s.generation
	var due []Module
	for _, f := range s.failed {
		if !now.Before(f.NextRetry) {
			due = append(due, f.Module)
		}
	}
	s.mu.Unlock()

	back := 0
	for _, m := range due {
		select {
		case s.previewSem <- struct{}{}: // shares the limit with previews
		case <-ctx.Done():
			return back
		}
		_, _, err := s.render(ctx, m)
		<-s.previewSem
		if ctx.Err() != nil {
			return back
		}
		s.mu.Lock()
		if gen != s.generation {
			s.mu.Unlock()
			return back // a rescan reset the lists
		}
		i := slices.IndexFunc(s.failed, func(f FailedModule) bool { return f.Module.ID == m.ID })
		if i < 0 {
			s.mu.Unlock()
			continue // removed meanwhile
		}
		f := s.failed[i]
		if err == nil {
			s.failed = slices.Delete(s.failed, i, i+1)
			s.modules = append(s.modules, f.Module) // its config may have changed meanwhile
			back++
			slog.Info("module works again, back in rotation", "module", m.ID, "attempts", f.Attempts)
		} else {
			f.Attempts++
			f.Error = err.Error()
			f.NextRetry = s.now().Add(retryDelay(f.Attempts))
			s.failed[i] = f
			slog.Info("module still failing", "module", m.ID, "attempts", f.Attempts, "next", f.NextRetry.Format(time.RFC3339))
		}
		s.mu.Unlock()
	}
	if back > 0 {
		s.publish() // devices may be waiting with nothing to show
	}
	return back
}

// setCurrent records the frame now on the matrix. Caller holds s.mu.
func (s *Server) setCurrent(m Module, img []byte, took time.Duration) {
	if s.current != nil && s.current.Module.ID != m.ID {
		s.previous = s.current.Module.ID
	}
	s.current = &Frame{Module: m, Image: img, At: time.Now(), Took: took}
	s.previews[m.ID] = cachedImage{img: img, at: time.Now()}
}

// Show renders one app now and makes it the current frame; the rotation
// carries on from the app after it. For one board (device isn't ""), the app
// is only handed to that board: the rotation and the others are left alone.
func (s *Server) Show(ctx context.Context, id, device string) (Module, error) {
	s.renderMu.Lock()
	defer s.renderMu.Unlock()

	m, _, gen, ok := s.lookup(id)
	if !ok {
		return Module{}, errNotFound
	}
	img, took, err := s.renderToShow(ctx, m)
	if ctx.Err() != nil {
		return Module{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.indexOf(id)
	if gen != s.generation || idx < 0 {
		return Module{}, errors.New("The app list changed while rendering. Please try again.")
	}
	if err != nil {
		s.failLocked(idx, m, err)
		return Module{}, err
	}
	if device != "" {
		s.queueLocked(&Frame{Module: m, Image: img, At: s.now(), Took: took}, device)
		return m, nil
	}
	s.playedLocked(idx, m.ID)
	s.setCurrent(m, img, took)
	s.queueLocked(s.current, "")
	return m, nil
}

func (s *Server) indexOf(id string) int {
	for i, m := range s.modules {
		if m.ID == id {
			return i
		}
	}
	return -1
}

// lookup finds a module in the rotation or the failed list.
func (s *Server) lookup(id string) (m Module, inRotation bool, gen int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexOf(id); i >= 0 {
		return s.modules[i], true, s.generation, true
	}
	for _, f := range s.failed {
		if f.Module.ID == id {
			return f.Module, false, s.generation, true
		}
	}
	return Module{}, false, s.generation, false
}

// Preview renders one app without touching the rotation. Results for the
// saved config are cached briefly, since every dashboard tile asks for one.
func (s *Server) Preview(ctx context.Context, m Module, useCache bool) ([]byte, error) {
	if useCache {
		s.mu.Lock()
		c, ok := s.previews[m.ID]
		s.mu.Unlock()
		if ok && time.Since(c.at) < previewTTL {
			return c.img, nil
		}
		if f := s.readyClip(m); f != nil {
			return f.Image, nil // any clip shows what the app looks like
		}
	}
	select {
	case s.previewSem <- struct{}{}:
		defer func() { <-s.previewSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	img, _, err := s.render(ctx, m)
	if err != nil {
		return nil, err
	}
	if useCache {
		s.mu.Lock()
		s.previews[m.ID] = cachedImage{img: img, at: time.Now()}
		s.mu.Unlock()
	}
	return img, nil
}

// Routes registers the API. Reads are open, so the display can poll without
// credentials; anything that changes state needs auth. Non-browser clients
// are unaffected by the cross-origin check, which only rejects state-changing
// requests a browser sends from another site.
func (s *Server) Routes(auth *Auth) http.Handler {
	s.auth = auth
	mux := http.NewServeMux()

	// The matrix and anyone viewing.
	mux.HandleFunc("GET /api/apps/execute", s.handleExecute)
	mux.HandleFunc("GET /api/apps/current", s.handleCurrent)
	mux.HandleFunc("GET /api/apps", s.handleApps)
	mux.HandleFunc("GET /api/apps/failed", s.handleFailed)
	mux.HandleFunc("GET /api/apps/preview", s.handlePreview)
	mux.HandleFunc("GET /api/apps/schema", s.handleSchema)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/routines", s.handleRoutines)
	mux.HandleFunc("GET /api/settings", s.handleSettings)

	// Admin.
	mux.HandleFunc("POST /api/apps/preview", auth.Require(s.handlePreviewWithConfig))
	mux.HandleFunc("POST /api/apps/skip", auth.Require(s.handleSkip))
	mux.HandleFunc("POST /api/apps/show", auth.Require(s.handleShow))
	mux.HandleFunc("GET /api/apps/config", auth.Require(s.handleGetConfig))
	mux.HandleFunc("PUT /api/apps/config", auth.Require(s.handlePutConfig))
	mux.HandleFunc("PUT /api/apps/rotation", auth.Require(s.handlePutRotation))
	mux.HandleFunc("DELETE /api/apps", auth.Require(s.handleRemove))
	mux.HandleFunc("POST /api/rescan", auth.Require(s.handleRescan))
	mux.HandleFunc("POST /api/routines", auth.Require(s.handleCreateRoutine))
	mux.HandleFunc("GET /api/playlists", s.handlePlaylists)
	mux.HandleFunc("POST /api/playlists", auth.Require(s.handleCreatePlaylist))
	mux.HandleFunc("PUT /api/playlists/all", auth.Require(s.handleAllApps))
	mux.HandleFunc("PUT /api/playlists/active", auth.Require(s.handleActivePlaylist))
	mux.HandleFunc("PUT /api/playlists/{id}", auth.Require(s.handleUpdatePlaylist))
	mux.HandleFunc("DELETE /api/playlists/{id}", auth.Require(s.handleDeletePlaylist))
	mux.HandleFunc("POST /api/message", auth.Require(s.handleMessage))
	mux.HandleFunc("PUT /api/routines/{id}", auth.Require(s.handleUpdateRoutine))
	mux.HandleFunc("DELETE /api/routines/{id}", auth.Require(s.handleDeleteRoutine))
	mux.HandleFunc("PUT /api/settings", auth.Require(s.handlePutSettings))
	mux.HandleFunc("GET /api/sources", auth.Require(s.handleSources))
	mux.HandleFunc("POST /api/sources/browse", auth.Require(s.handleBrowse))
	mux.HandleFunc("DELETE /api/sources/saved", auth.Require(s.handleForgetRepo))
	mux.HandleFunc("GET /api/sources/preview", auth.Require(s.handleRepoPreview))
	mux.HandleFunc("GET /api/sources/manifest", auth.Require(s.handleRepoManifest))
	mux.HandleFunc("GET /api/sources/traits", auth.Require(s.handleRepoTraits))
	mux.HandleFunc("GET /api/sources/catalog", auth.Require(s.handleRepoCatalog))
	mux.HandleFunc("POST /api/sources/install", auth.Require(s.handleInstall))
	mux.HandleFunc("POST /api/sources/update", auth.Require(s.handleUpdate))
	mux.HandleFunc("POST /api/uploads", auth.Require(s.handleUpload))
	mux.HandleFunc("GET /api/devices", auth.Require(s.handleDevices))
	mux.HandleFunc("POST /api/devices", auth.Require(s.handleAddDevice))
	mux.HandleFunc("DELETE /api/devices/{id}", auth.Require(s.handleRemoveDevice))
	mux.HandleFunc("GET /api/device/tls", auth.Require(s.handleDeviceTLS))
	mux.HandleFunc("GET /api/reactions", auth.Require(s.handleReactions))
	mux.HandleFunc("PUT /api/reactions", auth.Require(s.handlePutReactions))
	mux.HandleFunc("POST /api/reactions/trigger", auth.Require(s.handleTriggerReaction))
	mux.HandleFunc("GET /api/reactions/presets/{id}", s.handleReactionPreset)
	mux.HandleFunc("PUT /api/devices/{id}/buttons", auth.Require(s.handlePutButtons))
	mux.HandleFunc("PUT /api/devices/{id}/orientation", auth.Require(s.handlePutOrientation))
	mux.HandleFunc("POST /api/devices/{id}/wake", auth.Require(s.handleWake))
	mux.HandleFunc("POST /api/devices/{id}/identify", auth.Require(s.handleIdentify))
	mux.HandleFunc("PUT /api/devices/{id}/wifi-code", auth.Require(s.handlePutWifiCode))
	mux.HandleFunc("DELETE /api/devices/{id}/wifi-code", auth.Require(s.handleDeleteWifiCode))
	mux.HandleFunc("PUT /api/playback", auth.Require(s.handlePlayback))
	mux.HandleFunc("DELETE /api/brightness/override", auth.Require(s.handleClearOverride))

	// Paired matrices: device token, and HTTPS unless DEVICE_ALLOW_HTTP.
	mux.HandleFunc("GET /api/device/events", s.requireDevice(s.handleDeviceEvents))
	mux.HandleFunc("GET /api/device/next", s.requireDevice(s.handleDeviceNext))
	mux.HandleFunc("POST /api/device/button", s.requireDevice(s.handleDeviceButton))
	mux.HandleFunc("GET /api/device/wifi-code", s.requireDevice(s.handleDeviceWifiCode))
	mux.HandleFunc("GET /api/device/firmware", s.requireDevice(s.handleDeviceFirmware))

	// Firmware updates (firmware.go).
	mux.HandleFunc("GET /api/firmware", auth.Require(s.handleGetFirmware))
	mux.HandleFunc("PUT /api/firmware", auth.Require(s.handlePutFirmware))
	mux.HandleFunc("DELETE /api/firmware", auth.Require(s.handleDeleteFirmware))
	mux.HandleFunc("POST /api/firmware/check", auth.Require(s.handleCheckFirmware))
	mux.HandleFunc("PUT /api/firmware/releases", auth.Require(s.handlePutReleases))
	mux.HandleFunc("PUT /api/firmware/auto-install", auth.Require(s.handlePutAutoInstall))
	mux.HandleFunc("POST /api/devices/{id}/update", auth.Require(s.handleDeviceUpdate))

	// Sign-in.
	mux.HandleFunc("POST /api/login", auth.handleLogin)
	mux.HandleFunc("POST /api/logout", auth.handleLogout)
	mux.HandleFunc("GET /api/session", auth.handleSession)
	return http.NewCrossOriginProtection().Handler(mux)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("writing JSON response", "err", err)
	}
}
