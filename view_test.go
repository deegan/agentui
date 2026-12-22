package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestLayout(t *testing.T) {
	m := fixture(t)
	m.data.Rows[0].Dir = "/tmp/" + strings.Repeat("文字", 90) + "\x1b[2J\n\r\u202e"
	m.data.Rows[0].Model = "model\x1b]8;;url\a"
	m.data.Accounts[1].Tier = strings.Repeat("X", 100)
	for _, width := range []int{52, 57, 65, 69, 70, 77, 78, 79, 80, 85, 86, 94, 101, 110, 112, 119, 120, 143, 181} {
		for _, height := range []int{16, 18, 19, 22, 23, 24, 29, 30, 36, 40, 51} {
			for page := 0; page < 4; page++ {
				m.width, m.height, m.details, m.help, m.weekToggle = width, height, page == 1, page == 2, page == 3
				v := m.View()
				if strings.ContainsAny(ansi.Strip(v), "\r\u202e\x1b\a") {
					t.Fatal("unsafe control characters")
				}
				lines := strings.Split(v, "\n")
				if len(lines) != height {
					t.Fatalf("%dx%d has %d lines", width, height, len(lines))
				}
				for i, line := range lines {
					if n := lipgloss.Width(line); n != width {
						t.Fatalf("%dx%d page %d row %d has %d columns: %q", width, height, page, i, n, line)
					}
				}
			}
		}
	}
	m.width = 32
	if !strings.Contains(m.View(), "resize") {
		t.Fatal("missing resize hint")
	}
}

func TestDashboard(t *testing.T) {
	m := fixture(t)
	for _, want := range []string{"Rex", "Herdr", "gpt", "gemini", "opus", "not reported", "36%", "Token activity", "Token mix", "40%", "Last hour", "···········█"} {
		if !strings.Contains(ansi.Strip(m.View()), want) {
			t.Errorf("missing %s", want)
		}
	}
	m.data.Accounts[1].Weekly.Reset = m.data.At.Add(-time.Hour)
	m.details, m.cursor = true, 1
	if v := ansi.Strip(m.View()); !strings.Contains(v, "reset due") || strings.Contains(v, "36%") {
		t.Fatal("showing expired limit", v)
	}
	m.data.Rows = nil
	m.details = false
	if !strings.Contains(m.View(), "No sessions") {
		t.Fatal("missing empty state")
	}
}

func TestNavigationAndRefresh(t *testing.T) {
	m := fixture(t)
	step := func(message tea.Msg) tea.Cmd {
		if s, ok := message.(string); ok {
			message = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		}
		next, cmd := m.Update(message)
		m = next.(model)
		return cmd
	}
	step(tea.WindowSizeMsg{Width: 90, Height: 23})
	step(tea.KeyMsg{Type: tea.KeyDown})
	step(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.details || m.cursor != 1 || !strings.Contains(m.View(), "Session details") {
		t.Fatal("missing details")
	}
	s := m.data
	s.Rows = append([]sessionRow{}, s.Rows[1:]...)
	if step(s) == nil || m.cursor != 0 || !m.details {
		t.Fatal("lost selection")
	}
	step(tea.KeyMsg{Type: tea.KeyEsc})
	step("3")
	if m.details || m.filter != agy || len(m.rows()) != 1 {
		t.Fatal("filter")
	}
	step("0")
	step("a")
	if len(m.rows()) != 3 {
		t.Fatal("history")
	}
	step("G")
	if m.cursor != 2 {
		t.Fatal("end")
	}
	step("g")
	if m.cursor != 0 {
		t.Fatal("home")
	}
	step("w")
	if !strings.Contains(m.View(), "Weekly activity") {
		t.Fatal("missing heatmap")
	}
	step("h")
	if m.period != 3 {
		t.Fatal("range left")
	}
	step("l")
	if m.period != 0 {
		t.Fatal("range right")
	}
	step("?")
	if !m.help {
		t.Fatal("guide")
	}
	step("j")
	if m.cursor != 0 {
		t.Fatal("help stole navigation")
	}
	step("?")
	step("p")
	if !m.paused || step(tick(m.generation)) != nil {
		t.Fatal("pause")
	}
	prev := m.generation
	if step("p") == nil || !m.busy || step("r") != nil {
		t.Fatal("overlapping refresh")
	}
	step(s)
	if step(tick(prev)) != nil {
		t.Fatal("stale timer triggered")
	}
	if step(tick(m.generation)) == nil {
		t.Fatal("poll stopped")
	}
	if cmd := step("q"); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Fatal("cannot quit")
	}
}
