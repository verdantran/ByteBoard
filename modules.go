package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
)

// Module is a single pixlet app (.star file) plus the config.json that sat
// next to it, if any. Every .star file in a directory shares that
// directory's config.json.
type Module struct {
	StarFilePath string          `json:"starFilePath"`
	Config       json.RawMessage `json:"config"`

	// args are the key=value arguments passed to `pixlet render`, derived
	// from Config when the module is discovered.
	args []string
}

// FailedModule records a module that failed to render and why.
type FailedModule struct {
	Module Module `json:"module"`
	Error  string `json:"error"`
}

// configEntry is one item of a config.json: {"id": "...", "value": ...}.
type configEntry struct {
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
}

// FindModules walks dir recursively and returns every .star file in it.
func FindModules(dir string) ([]Module, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("star modules path unavailable: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("star modules path is not a directory: %s", dir)
	}

	var modules []Module
	configs := map[string]configResult{} // cache per directory

	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".star" {
			return nil
		}

		parent := filepath.Dir(path)
		cfg, ok := configs[parent]
		if !ok {
			cfg = loadConfig(filepath.Join(parent, "config.json"))
			configs[parent] = cfg
		}

		modules = append(modules, Module{
			StarFilePath: path,
			Config:       cfg.raw,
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
