package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"agentui/internal/usage"
)

func TestFirstRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	path := filepath.Join(home, ".config", "agentui", "config.json")
	c, warn, err := Load(path, home)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	if c.Paths.Codex != filepath.Join(home, ".codex") || c.Paths.Usage != filepath.Join(home, "state/omarchy/agents/usage") {
		t.Fatal(c.Paths)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	custom := `{"refresh_seconds":10, "show_history":true,"colors":{"claude":"#112233"},"paths":{"agy":"~/test"}}`
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	c, warn, err = Load(path, home)
	if err != nil || warn != "" || c.Refresh != 10 || !c.History || c.Colors[usage.Claude] != "#112233" || c.Colors[usage.Agy] == "" || c.Paths.Agy != filepath.Join(home, "test") {
		t.Fatal(c, warn, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != custom {
		t.Fatal("overwrote user config")
	}
}

func TestBadSettings(t *testing.T) {
	for _, raw := range []string{`null`, `{} {}`, `{"abc":1}`, `{"chart_range":"12h"}`, `{"refresh_seconds":0}`, `{"stale_after_minutes":-1}`, `{"colors":{"agy":""}}`, `{"colors":null}`, `{"colors":{"agy":"#QQFFFF"}}`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestHomeRelativeDataPaths(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "OPENCODE_DB"} {
		t.Setenv(name, "")
	}
	var p Paths
	p.Resolve(home)
	if p.OpenCode != filepath.Join(home, ".local/share/opencode") ||
		p.OpenCodeConfig != filepath.Join(home, ".config/opencode") ||
		p.Herdr != filepath.Join(home, ".config/herdr/session.json") ||
		p.Usage != filepath.Join(home, ".local/state/omarchy/agents/usage") {
		t.Fatalf("incorrect default paths: %+v", p)
	}
	t.Setenv("OPENCODE_DB", filepath.Join("~", "db", "other.db"))
	p = Paths{}
	p.Resolve(home)
	if p.OpenCode != filepath.Join(home, "db", "other.db") {
		t.Fatal(p.OpenCode)
	}
}

func TestOpenCodePathsAndUpgrade(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_DATA_HOME", home+"/data")
	t.Setenv("OPENCODE_DB", "dev.db")
	// A user's existing AgentUI configuration lacks the new color and paths.
	c, err := Parse([]byte(`{"refresh_seconds":4,"colors":{"claude":"#222222","codex":"#FFFFFF","agy":"#444444"}}`))
	if err != nil || c.Colors[usage.OpenCode] == "" || c.Colors[usage.Claude] != "#222222" {
		t.Fatal(c, err)
	}
	c.Paths.Resolve(home)
	if c.Paths.OpenCodeConfig != filepath.Join(home, "config", "opencode") || c.Paths.OpenCode != filepath.Join(home, "data", "opencode", "dev.db") {
		t.Fatal(c.Paths)
	}
	p := Paths{OpenCode: "~/other", OpenCodeConfig: "~/config2"}
	p.Resolve(home)
	if p.OpenCode != filepath.Join(home, "other") || p.OpenCodeConfig != filepath.Join(home, "config2") {
		t.Fatal(p)
	}
}
