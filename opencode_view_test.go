package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestOpenCodePathsAndUpgrade(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home+"/config")
	t.Setenv("XDG_DATA_HOME", home+"/data")
	t.Setenv("OPENCODE_DB", "dev.db")
	// A user's existing AgentUI configuration lacks the new color and paths.
	c, err := parseConfig([]byte(`{"refresh_seconds":4,"colors":{"claude":"#222222","codex":"#FFFFFF","agy":"#444444"}}`))
	if err != nil || c.Colors[opencode] == "" || c.Colors[claude] != "#222222" {
		t.Fatal(c, err)
	}
	c.Paths.resolve(home)
	if c.Paths.OpenCodeConfig != filepath.Join(home, "config", "opencode") || c.Paths.OpenCode != filepath.Join(home, "data", "opencode", "dev.db") {
		t.Fatal(c.Paths)
	}
	p := paths{OpenCode: "~/other", OpenCodeConfig: "~/config2"}
	p.resolve(home)
	if p.OpenCode != filepath.Join(home, "other") || p.OpenCodeConfig != filepath.Join(home, "config2") {
		t.Fatal(p)
	}
}

func TestOpenCodeDetectionAndUsage(t *testing.T) {
	openCodeEnv(t)
	t.Setenv("OPENCODE_DISABLE_PROJECT_CONFIG", "1")
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root+"/state")
	t.Setenv("XDG_DATA_HOME", root+"/data")
	t.Setenv("XDG_CONFIG_HOME", root+"/config")
	t.Setenv("OPENCODE_DB", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	c := testConfig(t)
	c.Paths.resolve(root)
	usageFile := filepath.Join(c.Paths.Usage, "opencode.json")
	writeLog(t, usageFile, `{"ready":false,"limits":[],"todayTotalTokens":0}`)
	var src collector
	// Test the empty record separately from /proc on hosts running OpenCode.
	base := src.scan(c)
	if base.hasOpenCode() && !base.OpenCode.Found {
		found := false
		for _, r := range base.Rows {
			found = found || r.Provider == opencode
		}
		if !found {
			t.Fatal("empty report activated OpenCode")
		}
	}
	writeLog(t, c.Paths.OpenCodeConfig+"/opencode.jsonc", `{"model":"ollama/local","provider":{"ollama":{"models":{"test":{}}},"cloud":{"models":{"other":{"limit":{"context":4096}}}}}}`)
	s := src.scan(c)
	if !s.hasOpenCode() || s.OpenCode.Model != "ollama/local" {
		t.Fatal(s.OpenCode)
	}
	writeLog(t, usageFile, `{"tierLabel":"Go","todayTotalTokens":50000,"limits":[{"label":"Rolling (5h)","percent":0.55},{"label":"Weekly (7-day)","percent":0.71},{"label":"Monthly","percent":0.91}]}`)
	now := time.Now().UnixMilli()
	writeLog(t, c.Paths.OpenCode+"/storage/message/one/oc.json", fmt.Sprintf(`{"id":"test","role":"assistant","modelID":"other","providerID":"cloud","time":{"created":%d},"tokens":{"input":10,"output":2,"reasoning":3,"cache":{"read":6,"write":2}}}`, now))
	s = src.scan(c)
	a := s.Accounts[3]
	if a.Short == nil || a.Short.Used != .55 || a.Weekly == nil || a.Weekly.Used != .71 || a.Monthly == nil || a.Monthly.Used != .91 {
		t.Fatal(a)
	}
	contextOK := false
	for _, r := range s.Rows {
		if r.Provider == opencode && r.ID == "one" {
			contextOK = r.ContextMax == 4096 && r.ContextUsed == 23
		}
	}
	if !contextOK {
		t.Fatal("configured context limit missing from OpenCode session")
	}
	p := s.series(time.Hour, 10, opencode)
	if p.Total.Total() != 23 || p.Peak != 23 || p.Sums[3] != 23 || a.Days[6] != 23 {
		t.Fatal(p)
	}
	if !strings.Contains(ansi.Strip(strings.Join((model{cfg: c, data: s, width: 120}).heatmap(), "\n")), "OpenCode") {
		t.Fatal("missing breakdown")
	}
}

func TestOpenCodeView(t *testing.T) {
	m := fixture(t)
	base := m.data
	key := func(k string) {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = next.(model)
	}
	key("4")
	key("o")
	if m.openCodeView || m.filter != "" || strings.Contains(m.View(), "OpenCode") {
		t.Fatal("enabled without data")
	}
	m.data.OpenCode = openCodeConfig{Found: true, Model: "ollama/test", Providers: []string{"ollama"}, Models: []string{"ollama/local", "ollama/test"}}
	m.data.Accounts = append(m.data.Accounts, account{Provider: opencode, Model: "cloud/example", Monthly: &Limit{Used: .84}})
	m.data.Rows = append(m.data.Rows, sessionRow{Session: Session{Provider: opencode, Model: "cloud/example", Live: true}})
	key("4")
	if len(m.rows()) != 1 || !strings.Contains(m.View(), "OpenCode tokens") {
		t.Fatal("filter failed")
	}
	key("o")
	out := ansi.Strip(m.View())
	for _, word := range []string{"cloud/example", "Default model", "ollama/test", "ollama/local", "Monthly", "84%"} {
		if !strings.Contains(out, word) {
			t.Fatalf("missing %s in %s", word, out)
		}
	}
	m.height = 16
	key("G")
	if !strings.Contains(m.View(), "Monthly") {
		t.Fatal("panel not scrollable")
	}
	key("o")
	for _, w := range []int{52, 68, 72, 80, 87, 94, 103, 104, 108, 119, 120, 168} {
		for _, h := range []int{16, 18, 19, 22, 24, 32, 40, 52} {
			for page := 0; page < 5; page++ {
				m.width, m.height = w, h
				m.openCodeView, m.details, m.help, m.weekToggle = page == 1, page == 2, page == 3, page == 4
				lines := strings.Split(m.View(), "\n")
				if len(lines) != h {
					t.Fatalf("size %dx%d page %d: %d lines", w, h, page, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) != w {
						t.Fatalf("size %dx%d page %d: %q", w, h, page, l)
					}
				}
			}
		}
	}
	m.openCodeView = true
	next, _ := m.Update(base)
	m = next.(model)
	if m.openCodeView || m.filter != "" {
		t.Fatal("stale filter after source removed")
	}
}
