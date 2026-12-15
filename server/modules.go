package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Module is a single pixlet app (.star file) plus its config.
type Module struct {
	// ID is unique across sources: the source label plus the file's path
	// inside it, e.g. "local/clock/clock.star" or
	// "github/verdantran/community/apps/bigclock/big_clock.star".
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Source       string          `json:"source"` // local, github or upload
	StarFilePath string          `json:"starFilePath"`
	Config       json.RawMessage `json:"config"`
	Removable    bool            `json:"removable"`

	// args are the key=value arguments passed to `pixlet render`, derived
	// from Config when the module is discovered.
	args []string
}

// FailedModule records a module that failed to render and why.
type FailedModule struct {
	Module Module `json:"module"`
	Error  string `json:"error"`
	// Attempts counts failed renders; NextRetry is when it's tried again.
	Attempts  int       `json:"attempts"`
	NextRetry time.Time `json:"nextRetry"`
}

// configEntry is one item of a config.json: {"id": "...", "value": ...}.
type configEntry struct {
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
}

// ModuleRoot is a directory apps are discovered in.
type ModuleRoot struct {
	Label     string // first segment of every ID found here
	Dir       string
	Source    string
	Removable bool // apps here were installed through the API and can be removed through it
	Optional  bool // a missing directory is not an error
}

// FindModules walks dir recursively and returns every .star file in it.
func FindModules(dir string) ([]Module, error) {
	return FindModulesIn([]ModuleRoot{{Label: "local", Dir: dir, Source: "local"}}, nil)
}

// FindModulesIn discovers apps in every root. overrides maps a module ID to
// config saved through the API, which replaces the config.json next to the app.
func FindModulesIn(roots []ModuleRoot, overrides map[string]json.RawMessage) ([]Module, error) {
	var modules []Module
	for _, root := range roots {
		found, err := findInRoot(root, overrides)
		if err != nil {
			return nil, err
		}
		modules = append(modules, found...)
	}
	return modules, nil
}

func findInRoot(root ModuleRoot, overrides map[string]json.RawMessage) ([]Module, error) {
	info, err := os.Stat(root.Dir)
	if errors.Is(err, fs.ErrNotExist) && root.Optional {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("star modules path unavailable: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("star modules path is not a directory: %s", root.Dir)
	}

	var modules []Module
	configs := map[string]configResult{} // cache per directory
	manifests := map[string]manifest{}

	err = filepath.WalkDir(root.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Regular files only: symlinks are skipped so an app can't point
		// pixlet (or the config reader) at files outside its folder.
		if !d.Type().IsRegular() || filepath.Ext(p) != ".star" {
			return nil
		}
		rel, err := filepath.Rel(root.Dir, p)
		if err != nil {
			return err
		}
		id := root.Label + "/" + filepath.ToSlash(rel)

		parent := filepath.Dir(p)
		cfg, ok := configs[parent]
		if !ok {
			cfg = loadConfig(filepath.Join(parent, "config.json"))
			configs[parent] = cfg
		}
		if raw, ok := overrides[id]; ok {
			if args, err := configArgs(raw); err == nil {
				cfg = configResult{raw: raw, args: args}
			} else {
				slog.Error("ignoring saved config", "module", id, "err", err)
			}
		}
		man, ok := manifests[parent]
		if !ok {
			man = loadManifest(filepath.Join(parent, "manifest.yaml"))
			manifests[parent] = man
		}
		if !isEntryPoint(man, parent, d.Name()) {
			return nil // a helper the app's main file loads
		}

		modules = append(modules, Module{
			ID:           id,
			Name:         moduleName(man, d.Name()),
			Source:       root.Source,
			StarFilePath: p,
			Config:       cfg.raw,
			Removable:    root.Removable,
			args:         cfg.args,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return modules, nil
}

type configResult struct {
	raw  json.RawMessage
	args []string
}

// loadConfig reads a config.json. A missing file means no config; an
// unreadable or malformed one is logged and treated as no config, so the
// module still runs with pixlet's defaults.
func loadConfig(path string) configResult {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return configResult{}
	}
	if err != nil {
		slog.Error("reading config file", "path", path, "err", err)
		return configResult{}
	}

	args, err := configArgs(data)
	if err != nil {
		slog.Error("parsing config file", "path", path, "err", err)
		return configResult{}
	}
	return configResult{raw: json.RawMessage(data), args: args}
}

// configArgs turns a config.json into `id=value` arguments for pixlet. The
// file may be either an array of {id, value} entries or an object whose
// values are {id, value} entries.
func configArgs(data []byte) ([]string, error) {
	var entries []configEntry

	var list []configEntry
	if err := json.Unmarshal(data, &list); err == nil {
		entries = list
	} else {
		var obj map[string]configEntry
		if err := json.Unmarshal(data, &obj); err != nil {
			return nil, errors.New("config must be an array or object of {\"id\", \"value\"} entries")
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys) // stable argument order
		for _, k := range keys {
			entries = append(entries, obj[k])
		}
	}

	args := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.ID == "" {
			return nil, errors.New("config entry is missing \"id\"")
		}
		// The id becomes the start of a pixlet argument, so it must not be
		// able to pass for one of pixlet's own options.
		if !validConfigID(e.ID) {
			return nil, fmt.Errorf("config id %q may only use letters, digits, '_', '-' and '.', and must start with a letter, digit or '_'", e.ID)
		}
		args = append(args, e.ID+"="+configValue(e.Value))
	}
	return args, nil
}

// configValue renders a JSON value as a pixlet argument: strings without
// their quotes, everything else (numbers, booleans, objects) as JSON text.
func configValue(v json.RawMessage) string {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}
	return string(v)
}

// isEntryPoint says whether a .star file is an app in its own right. When
// the manifest names the app's file and that file exists, the directory's
// other .star files are helpers it loads, not apps.
func isEntryPoint(man manifest, dir, name string) bool {
	if man.fileName == "" || man.fileName == name {
		return true
	}
	info, err := os.Lstat(filepath.Join(dir, man.fileName))
	return err != nil || !info.Mode().IsRegular()
}

// manifest holds the two fields of a community app's manifest.yaml we use.
type manifest struct {
	name     string
	fileName string
	summary  string
	desc     string
	author   string
}

// loadManifest reads a manifest.yaml; see parseManifest.
func loadManifest(p string) manifest {
	data, err := os.ReadFile(p)
	if err != nil || len(data) > 64<<10 {
		return manifest{}
	}
	return parseManifest(data)
}

// parseManifest reads the few top-level fields we use from a pixlet
// manifest.yaml. Manifests are flat key: value files, so this avoids a YAML
// dependency; folded (>) and literal (|) values are joined into one line.
func parseManifest(data []byte) manifest {
	fields := map[string]string{}
	var key string
	var block []string
	flush := func() {
		if key != "" {
			fields[key] = strings.Join(block, " ")
		}
		key, block = "", nil
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		if key != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.TrimSpace(line) == "") {
			if t := strings.TrimSpace(line); t != "" {
				block = append(block, t)
			}
			continue
		}
		flush()
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(k, " ") || strings.HasPrefix(k, "#") {
			continue
		}
		switch v = strings.TrimSpace(v); v {
		case ">", ">-", "|", "|-", "":
			key = k
		default:
			fields[k] = unquote(v)
		}
	}
	flush()
	return manifest{name: fields["name"], fileName: fields["fileName"], summary: fields["summary"], desc: fields["desc"], author: fields["author"]}
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	return s
}

// moduleName is the manifest's name when the manifest describes this file,
// otherwise the file name in title case ("big_clock.star" -> "Big Clock").
func moduleName(m manifest, file string) string {
	if m.name != "" && (m.fileName == "" || m.fileName == file) {
		return m.name
	}
	return titleCase(strings.TrimSuffix(file, path.Ext(file)))
}

func titleCase(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// validConfigID reports whether id is safe to put in front of "=value" on
// pixlet's command line: a name, never something starting with "-".
func validConfigID(id string) bool {
	if id == "$tz" { // Pixlet's built-in timezone setting.
		return true
	}
	if len(id) > 100 {
		return false
	}
	for i, c := range id {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_':
		case i > 0 && (c == '-' || c == '.'):
		default:
			return false
		}
	}
	return id != ""
}
