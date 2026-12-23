// Package config loads AgentUI settings and resolves local data paths.
package config

import (
	"bytes"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"agentui/internal/usage"
)

//go:embed config.json
var defaultJSON []byte

// Config contains the dashboard settings, including source locations.
type Config struct {
	Refresh int               `json:"refresh_seconds"`
	Range   string            `json:"chart_range"`
	History bool              `json:"show_history"`
	Stale   int               `json:"stale_after_minutes"`
	Colors  map[string]string `json:"colors"`
	Paths   Paths             `json:"paths"`
}

// Paths identifies the local data sources read by the dashboard.
type Paths struct {
	Claude         string `json:"claude"`
	Codex          string `json:"codex"`
	Agy            string `json:"agy"`
	OpenCode       string `json:"opencode"`
	OpenCodeConfig string `json:"opencode_config"`
	Herdr          string `json:"herdr_session"`
	Usage          string `json:"omarchy_usage"`
}

func envPath(name, fallback string) string {
	if s := os.Getenv(name); s != "" {
		return s
	}
	return fallback
}

// Resolve fills in omitted paths and expands home-relative paths in place.
func (p *Paths) Resolve(home string) {
	// filepath.Join converts ~/ to a backslash on Windows.
	underHome := func(path string) bool {
		return len(path) >= 2 && path[0] == '~' && os.IsPathSeparator(path[1])
	}
	resolve := func(path *string, fallback string) {
		if *path == "" {
			*path = fallback
		}
		if underHome(*path) {
			*path = filepath.Join(home, (*path)[2:])
		}
	}
	resolve(&p.Claude, envPath("CLAUDE_CONFIG_DIR", "~/.claude"))
	resolve(&p.Codex, envPath("CODEX_HOME", "~/.codex"))
	resolve(&p.Agy, "~/.gemini/antigravity-cli")
	db := strings.TrimSpace(os.Getenv("OPENCODE_DB"))
	if !filepath.IsAbs(db) && !underHome(db) {
		db = filepath.Join(envPath("XDG_DATA_HOME", "~/.local/share"), "opencode", db)
	}
	resolve(&p.OpenCode, db)
	resolve(&p.OpenCodeConfig, filepath.Join(envPath("XDG_CONFIG_HOME", "~/.config"), "opencode"))
	resolve(&p.Herdr, filepath.Join(envPath("XDG_CONFIG_HOME", "~/.config"), "herdr/session.json"))
	resolve(&p.Usage, filepath.Join(envPath("XDG_STATE_HOME", "~/.local/state"), "omarchy/agents/usage"))
}

// Parse applies JSON overrides to the embedded defaults and validates the result.
func Parse(data []byte) (Config, error) {
	var c Config
	if err := json.Unmarshal(defaultJSON, &c); err != nil {
		return c, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, err
	}
	if !json.Valid(data) || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return c, errors.New("expected a single JSON object")
	}
	if c.Refresh < 1 || c.Refresh > 3600 || c.Stale < 1 || c.Stale > 10080 {
		return c, errors.New("refresh_seconds must be 1–3600 and stale_after_minutes 1–10080")
	}
	if !slices.Contains(usage.Ranges[:], c.Range) {
		return c, errors.New("chart_range must be 1h, 6h, 24h or 7d")
	}
	for _, name := range usage.Providers {
		value := c.Colors[name]
		if _, err := hex.DecodeString(strings.TrimPrefix(value, "#")); err != nil || len(value) != 7 || value[0] != '#' {
			return c, fmt.Errorf("colors.%s must be a #RRGGBB color", name)
		}
	}
	return c, nil
}

// Load reads the settings at path and resolves the source paths.
// Creating the default file is optional on read-only systems. Never replace
// an existing config, including a file the user is in the middle of editing.
func Load(path, home string) (Config, string, error) {
	var warning string
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
			var f *os.File
			f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err == nil {
				_, err = f.Write(defaultJSON)
				err = errors.Join(err, f.Close())
			}
		}
		if errors.Is(err, os.ErrExist) {
			data, err = os.ReadFile(path)
		} else {
			if err != nil {
				warning = "Cannot create config, using defaults"
			}
			data, err = defaultJSON, nil
		}
	}
	if err != nil {
		return Config{}, "", err
	}
	c, err := Parse(data)
	if err != nil {
		return c, "", fmt.Errorf("%s: %w", path, err)
	}
	c.Paths.Resolve(home)
	return c, warning, nil
}
