package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// A configured default and a list of choices describe different things.
// Neither is evidence that a session has used a model.
type openCodeConfig struct {
	Found             bool
	Model             string
	Providers, Models []string
	Context           map[string]int64
}

// Keep only literal IDs. Never expand arbitrary environment or file references
// from a project, or include input text in parse errors.
const openCodeID = `[a-zA-Z0-9_][a-zA-Z0-9_.:@+~#-]*`

var openCodeProviderID = regexp.MustCompile(`^` + openCodeID + `$`)
var openCodeModelID = regexp.MustCompile(`^` + openCodeID + `(/` + openCodeID + `)+$`)

func readOpenCodeConfig(dir, project string) (openCodeConfig, error) {
	managed := "/etc/opencode"
	switch runtime.GOOS {
	case "darwin":
		managed = "/Library/Application Support/opencode"
	case "windows":
		managed = filepath.Join(envPath("ProgramData", `C:\ProgramData`), "opencode")
	}
	return readOpenCodeLayers(dir, project, managed)
}

func readOpenCodeLayers(dir, project, managed string) (openCodeConfig, error) {
	cfg := openCodeConfig{Context: make(map[string]int64)}
	var firstErr error
	var enabled, disabled []string
	names := make(map[string]bool)
	models := make(map[string]bool)
	type provider struct{ Models map[string]json.RawMessage }
	merge := func(data []byte) {
		cfg.Found = true
		var doc struct {
			Model               *string
			Provider, Providers map[string]provider
			Enabled             []string `json:"enabled_providers"`
			Disabled            []string `json:"disabled_providers"`
		}
		if json.Unmarshal(stripOpenCodeComments(data), &doc) != nil {
			if firstErr == nil {
				firstErr = errors.New("invalid OpenCode JSON or JSONC")
			}
			return
		}
		if doc.Model != nil {
			cfg.Model = *doc.Model
		}
		if doc.Enabled != nil {
			enabled = doc.Enabled
		}
		if doc.Disabled != nil {
			disabled = doc.Disabled
		}
		for _, providers := range []map[string]provider{doc.Provider, doc.Providers} {
			for id, p := range providers {
				names[id] = true
				for model, raw := range p.Models {
					key := id + "/" + model
					models[key] = true
					var m struct{ Limit struct{ Context *int64 } }
					if json.Unmarshal(raw, &m) == nil && m.Limit.Context != nil {
						cfg.Context[key] = max(0, *m.Limit.Context)
					}
				}
			}
		}
	}
	read := func(path string) {
		if path == "" {
			return
		}
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			return
		}
		if err == nil && info.Mode().IsRegular() && info.Size() <= 4<<20 {
			if data, err := os.ReadFile(path); err == nil {
				merge(data)
				return
			}
		}
		if firstErr == nil {
			firstErr = errors.New("cannot read OpenCode configuration")
		}
	}
	fromDir := func(d string) {
		if d == "" {
			return
		}
		read(filepath.Join(d, "opencode.json"))
		read(filepath.Join(d, "opencode.jsonc"))
	}
	if dir != "" {
		read(filepath.Join(dir, "config.json"))
	}
	fromDir(dir)
	read(os.Getenv("OPENCODE_CONFIG"))
	off := os.Getenv("OPENCODE_DISABLE_PROJECT_CONFIG")
	if project != "" && off != "1" && !strings.EqualFold(off, "true") {
		// All direct configs precede all .opencode configs. In each pass,
		// a closer directory wins over its ancestors.
		var dirs []string
		for d := filepath.Clean(project); ; d = filepath.Dir(d) {
			dirs = append(dirs, d)
			if d == filepath.Dir(d) {
				break
			}
		}
		slices.Reverse(dirs)
		for _, d := range dirs {
			fromDir(d)
		}
		for _, d := range dirs {
			fromDir(filepath.Join(d, ".opencode"))
		}
	}
	fromDir(os.Getenv("OPENCODE_CONFIG_DIR"))
	if inline := os.Getenv("OPENCODE_CONFIG_CONTENT"); inline != "" {
		merge([]byte(inline))
	}
	fromDir(managed)

	if openCodeModelID.MatchString(cfg.Model) {
		id, _, _ := strings.Cut(cfg.Model, "/")
		names[id] = true
		models[cfg.Model] = true
	}
	for _, id := range enabled {
		names[id] = true
	}
	for id := range names {
		if !openCodeProviderID.MatchString(id) || slices.Contains(disabled, id) || enabled != nil && !slices.Contains(enabled, id) {
			delete(names, id)
		}
	}
	for model := range models {
		id, _, _ := strings.Cut(model, "/")
		if !names[id] || !openCodeModelID.MatchString(model) {
			delete(models, model)
			delete(cfg.Context, model)
		}
	}
	if !models[cfg.Model] {
		cfg.Model = ""
	}
	cfg.Providers = slices.Sorted(maps.Keys(names))
	cfg.Models = slices.Sorted(maps.Keys(models))
	return cfg, firstErr
}

// Remove comments and trailing commas outside strings in the private file
// buffer. Leave all other syntax validation to encoding/json.
func stripOpenCodeComments(src []byte) []byte {
	src = bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))
	last := -1
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '"':
			for i++; i < len(src); i++ {
				if src[i] == '"' {
					break
				}
				if src[i] == '\\' {
					i++
				}
			}
		case '/':
			if i+1 >= len(src) {
				return nil
			}
			start := i
			switch src[i+1] {
			case '/':
				for i < len(src) && src[i] != '\n' && src[i] != '\r' {
					i++
				}
			case '*':
				end := bytes.Index(src[i+2:], []byte("*/"))
				if end < 0 {
					return nil
				}
				i += end + 4
			default:
				return nil
			}
			for j := start; j < i; j++ {
				src[j] = ' '
			}
			i--
			continue
		case ' ', '\n', '\r', '\t':
			continue
		case '}', ']':
			if last >= 0 && src[last] == ',' {
				src[last] = ' '
			}
		}
		last = i
	}
	return src
}
