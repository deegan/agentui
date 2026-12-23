package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"agentui/internal/usage"
)

func TestOpenCodeView(t *testing.T) {
	m := fixture(t)
	base := m.data
	key := func(k string) {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = next.(Model)
	}
	key("4")
	key("o")
	if m.openCodeView || m.filter != "" || strings.Contains(m.View(), "OpenCode") {
		t.Fatal("enabled without data")
	}
	m.data.OpenCode = usage.OpenCodeConfig{Found: true, Model: "ollama/test", Providers: []string{"ollama"}, Models: []string{"ollama/local", "ollama/test"}}
	m.data.Accounts = append(m.data.Accounts, usage.Account{Provider: usage.OpenCode, Model: "cloud/example", Monthly: &usage.Limit{Used: .84}})
	m.data.Rows = append(m.data.Rows, usage.SessionRow{Session: usage.Session{Provider: usage.OpenCode, Model: "cloud/example", Live: true}})
	if !strings.Contains(ansi.Strip(strings.Join(m.heatmap(), "\n")), "OpenCode") {
		t.Fatal("missing breakdown")
	}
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
	m = next.(Model)
	if m.openCodeView || m.filter != "" {
		t.Fatal("stale filter after source removed")
	}
}
