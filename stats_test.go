package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testConfig(t *testing.T) config {
	t.Helper()
	c, err := parseConfig(defaultJSON)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFirstRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	path := filepath.Join(home, ".config", "agentui", "config.json")
	c, warn, err := loadConfig(path, home)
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
	c, warn, err = loadConfig(path, home)
	if err != nil || warn != "" || c.Refresh != 10 || !c.History || c.Colors[claude] != "#112233" || c.Colors[agy] == "" || c.Paths.Agy != filepath.Join(home, "test") {
		t.Fatal(c, warn, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != custom {
		t.Fatal("overwrote user config")
	}
}

func TestBadSettings(t *testing.T) {
	for _, raw := range []string{`null`, `{} {}`, `{"abc":1}`, `{"chart_range":"12h"}`, `{"refresh_seconds":0}`, `{"stale_after_minutes":-1}`, `{"colors":{"agy":""}}`, `{"colors":null}`, `{"colors":{"agy":"#QQFFFF"}}`} {
		if _, err := parseConfig([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestLimits(t *testing.T) {
	var a account
	path := filepath.Join(t.TempDir(), "claude.json")
	data := `{"limitsFetchedAt":1770000000000,"limits":[
	{"label":"Session (5-hour)","percent":0,"resetsAt":"2026-02-02T03:00:00+00:00"},
	{"label":"Weekly (7-day)","percent":0.559},
	{"label":"Opus Weekly","percent":0.49},
	{"label":"Weekly (7-day)","percent":null}
	]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.readLimits(path); err != nil {
		t.Fatal(err)
	}
	if a.Short == nil || a.Short.Used != 0 || a.Weekly == nil || a.Weekly.Used != .559 || a.Short.Reset.IsZero() {
		t.Fatal(a)
	}
	now := a.Short.At.Add(time.Minute)
	if _, stale := a.quotaAge(now, 20); stale {
		t.Fatal("fresh reading stale")
	}
	a.Weekly.At = now.Add(-time.Hour)
	if _, stale := a.quotaAge(now, 20); !stale {
		t.Fatal("old weekly reading reported as fresh")
	}
	a.Weekly.At = now
	a.Short.Stale = true
	if _, stale := a.quotaAge(now, 20); !stale {
		t.Fatal("explicitly stale reading reported as fresh")
	}
	if !a.Short.expired(a.Short.Reset) || a.Weekly.expired(now) {
		t.Fatal("expiration")
	}
}

func fixture(t *testing.T) model {
	m := newModel(testConfig(t))
	m.width, m.height, m.busy = 120, 36, false
	now := time.Date(2026, 1, 7, 0, 10, 0, 0, time.FixedZone("local", 3600))
	m.data.At = now
	for _, provider := range []string{claude, codex, agy} {
		m.data.Accounts = append(m.data.Accounts, account{Provider: provider})
	}
	m.data.Accounts[1].Weekly = &Limit{Used: .33, At: now.Add(-10 * time.Minute)}
	m.data.aggregate([]Session{
		{ID: "first", Provider: claude, Model: "opus", Host: "Rex", Live: true, Dir: "/a/project", Last: now,
			Events: []Event{{At: now, Tokens: Tokens{Input: 20, Read: 100, Output: 10}}}},
		{ID: "second", Provider: codex, Model: "gpt", Dir: "/b/project", Live: true, Host: "Herdr", Pane: "w1:p2", Last: now.Add(-time.Minute), Weekly: &Limit{Used: .36, At: now},
			ContextUsed: 400, ContextMax: 1000, Events: []Event{{At: now.Add(-time.Hour), Tokens: Tokens{Input: 50}}}},
		{ID: "worker", Provider: codex, Parent: "second", Model: "different", Events: []Event{{At: now.Add(-time.Minute), Tokens: Tokens{Output: 12}}}},
		{ID: "nested", Provider: codex, Parent: "worker", Events: []Event{{At: now.Add(-time.Minute), Tokens: Tokens{Read: 34}}}},
		{ID: "first", Provider: agy, Model: "gemini", Saved: true, Last: now.Add(-time.Hour), Events: []Event{{At: now.Add(-time.Hour - time.Second), Tokens: Tokens{Write: 4}}}},
		{ID: "old", Provider: claude, Model: "old", Last: now.Add(-14 * 24 * time.Hour), Events: []Event{{At: now.Add(-14 * 24 * time.Hour), Tokens: Tokens{Read: 44}}}},
	})
	return m
}

func TestAggregateAndSeries(t *testing.T) {
	m := fixture(t)
	s := m.data
	if len(s.Rows) != 4 || len(m.rows()) != 3 {
		t.Fatalf("rows: %v", s.Rows)
	}
	r := s.Rows[1]
	if r.Usage.Total() != 96 || r.Children != 2 || r.Model != "gpt" || r.ContextUsed != 400 || r.Recent[11] != 46 {
		t.Fatal(r)
	}
	if s.Accounts[1].Weekly.Used != .36 || s.Accounts[1].Short != nil {
		t.Fatal("limit precedence")
	}
	if s.Accounts[1].Days[5] != 50 || s.Accounts[1].Days[6] != 46 {
		t.Fatal("local date boundary", s.Accounts[1].Days)
	}
	p := s.series(time.Hour, 12, "")
	if p.Total.Total() != 226 || p.Peak != 176 || p.Bars[0][1] != 50 || p.Bars[11][0] != 130 || p.Sums != (bins{130, 96, 0}) {
		t.Fatal(p)
	}
	if s.series(7*24*time.Hour, 1, agy).Total.Total() != 4 {
		t.Fatal("wrong filtered total")
	}
	if p := s.series(time.Hour, 20, agy); p.Peak != 0 || p.Total.Total() != 0 {
		t.Fatal(p)
	}
}

func TestLocalCollector(t *testing.T) {
	c := testConfig(t)
	root := t.TempDir()
	c.Paths = paths{Claude: filepath.Join(root, "claude"), Codex: filepath.Join(root, "codex"), Agy: root, Herdr: filepath.Join(root, "herdr.json"), Usage: root}
	writeLog(t, c.Paths.Herdr, `{"workspaces":[{"id":"w1","public_pane_numbers":{"foo":2},"tabs":[{"panes":{"foo":{"agent_name":"test","agent_session":{"agent":"codex","kind":"id","value":"x"}}}}]}]}`)
	writeLog(t, filepath.Join(c.Paths.Usage, "codex.json"), `{"limits":[{"label":"Weekly (7-day)","percent":0.45}]}`)
	writeLog(t, filepath.Join(c.Paths.Usage, "claude.json"), "{malformed")
	writeLog(t, filepath.Join(c.Paths.Codex, "sessions", "one.jsonl"), `{"type":"session_meta","payload":{"id":"x"}}
{"type":"turn_context","payload":{"model":"gpt"}}
{"type":"token_usage_record","payload":{"response_id":"r","usage":{"input_tokens":10,"output_tokens":2}}}
`)
	var src collector
	for i := 0; i < 2; i++ {
		s := src.scan(c)
		if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "claude") {
			t.Fatal(s.Warnings)
		}
		if s.Accounts[1].Weekly.Used != .45 || s.Accounts[1].Model != "gpt" {
			t.Fatal(s.Accounts[1])
		}
		found := false
		for _, r := range s.Rows {
			if r.ID == "x" && r.Host == "Herdr" && r.Name == "test" && r.Usage.Total() == 12 {
				found = true
			}
		}
		if !found {
			t.Fatal("missing session")
		}
	}
}

func TestHomeRelativeDataPaths(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "OPENCODE_DB"} {
		t.Setenv(name, "")
	}
	var p paths
	p.resolve(home)
	if p.OpenCode != filepath.Join(home, ".local/share/opencode") ||
		p.OpenCodeConfig != filepath.Join(home, ".config/opencode") ||
		p.Herdr != filepath.Join(home, ".config/herdr/session.json") ||
		p.Usage != filepath.Join(home, ".local/state/omarchy/agents/usage") {
		t.Fatalf("incorrect default paths: %+v", p)
	}
	t.Setenv("OPENCODE_DB", filepath.Join("~", "db", "other.db"))
	p = paths{}
	p.resolve(home)
	if p.OpenCode != filepath.Join(home, "db", "other.db") {
		t.Fatal(p.OpenCode)
	}
}
