package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"agentui/internal/config"
	"agentui/internal/usage"
)

func fixture(t *testing.T) Model {
	t.Helper()
	cfg, err := config.Parse([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 7, 0, 10, 0, 0, time.FixedZone("local", 3600))
	data := usage.Snapshot{At: now}
	for _, provider := range []string{usage.Claude, usage.Codex, usage.Agy} {
		data.Accounts = append(data.Accounts, usage.Account{Provider: provider})
	}
	data.Aggregate([]usage.Session{
		{ID: "first", Provider: usage.Claude, Model: "opus", Host: "Rex", Live: true, Dir: "/a/project", Last: now,
			Events: []usage.Event{{At: now, Tokens: usage.Tokens{Input: 20, Read: 100, Output: 10}}}},
		{ID: "second", Provider: usage.Codex, Model: "gpt", Dir: "/b/project", Live: true, Host: "Herdr", Pane: "w1:p2", Last: now.Add(-time.Minute),
			Weekly: &usage.Limit{Used: .36, At: now}, ContextUsed: 400, ContextMax: 1000},
		{ID: "first", Provider: usage.Agy, Model: "gemini", Saved: true, Last: now.Add(-time.Hour)},
		{ID: "old", Provider: usage.Claude, Model: "old", Last: now.Add(-14 * 24 * time.Hour)},
	})
	m := New(cfg, "", func() usage.Snapshot { return data })
	m.data = data
	m.width, m.height, m.busy = 120, 36, false
	return m
}

func TestLayout(t *testing.T) {
	m := fixture(t)
	m.data.Rows[0].Dir = "/tmp/" + strings.Repeat("文字", 90) + "\x1b[2J\n\r\u202e"
	m.data.Rows[0].Model = "model\x1b]8;;url\a"
	m.data.Rows[1].HerdrSession = "team\x1b[2J\n\r\u202e"
	m.data.Rows[1].HerdrLabel = strings.Repeat("文字", 90)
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
	if len(m.rows()) != 3 {
		t.Fatalf("unexpected tracked sessions: %+v", m.rows())
	}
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

func TestSnapshot(t *testing.T) {
	want := fixture(t)
	want.warning = "config warning"
	want.data.Warnings = []string{"source\nwarning"}
	scans := 0
	m := New(want.cfg, want.warning, func() usage.Snapshot {
		scans++
		return want.data
	})
	frame, warnings := m.Snapshot(want.width, want.height)
	if scans != 1 || frame != want.View() {
		t.Fatal("snapshot should render the same dashboard after a single scan")
	}
	if len(warnings) != 2 || warnings[0] != want.warning || warnings[1] != "sourcewarning" {
		t.Fatalf("unexpected snapshot warnings: %q", warnings)
	}
}

func TestNavigationAndRefresh(t *testing.T) {
	m := fixture(t)
	step := func(message tea.Msg) tea.Cmd {
		if s, ok := message.(string); ok {
			message = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		}
		next, cmd := m.Update(message)
		m = next.(Model)
		return cmd
	}
	step(tea.WindowSizeMsg{Width: 90, Height: 23})
	step(tea.KeyMsg{Type: tea.KeyDown})
	step(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.details || m.cursor != 1 || !strings.Contains(m.View(), "Session details") {
		t.Fatal("missing details")
	}
	s := m.data
	s.Rows = append([]usage.SessionRow{}, s.Rows[1:]...)
	if step(s) == nil || m.cursor != 0 || !m.details {
		t.Fatal("lost selection")
	}
	step(tea.KeyMsg{Type: tea.KeyEsc})
	step("3")
	if m.details || m.filter != usage.Agy || len(m.rows()) != 1 {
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

func TestHerdrGrouping(t *testing.T) {
	m := fixture(t)
	m.data.Rows = nil
	m.data.Aggregate([]usage.Session{
		{Provider: usage.Claude, ID: "outside", Host: "Rex", Live: true, Last: m.data.At},
		{Provider: usage.Claude, ID: "alpha1", Host: "Herdr+Rex", HerdrSession: "alpha", Live: true, Last: m.data.At},
		{Provider: usage.Codex, ID: "beta1", Host: "Herdr", HerdrSession: "beta", Live: true, Last: m.data.At.Add(-time.Minute)},
		{Provider: usage.Codex, ID: "alpha2", Host: "Herdr", HerdrSession: "alpha", Saved: true},
		{Provider: usage.Agy, ID: "alpha3", Host: "Herdr", HerdrSession: "alpha", Saved: true},
		{Provider: usage.Claude, ID: "alpha4", Host: "Herdr", HerdrSession: "alpha", Saved: true},
		{Provider: usage.Claude, ID: "alpha5", Host: "Herdr", HerdrSession: "alpha", Saved: true},
		{Provider: usage.Claude, ID: "past"},
	})
	rows := m.rows()
	if len(rows) != 7 {
		t.Fatal(rows)
	}
	for i, id := range []string{"alpha1", "alpha2", "alpha3", "alpha4", "alpha5", "beta1", "outside"} {
		if rows[i].ID != id {
			t.Fatalf("row %d: want %s, got %s", i, id, rows[i].ID)
		}
	}
	table := func(height int) string {
		return ansi.Strip(strings.Join(m.table(rows, height), "\n"))
	}
	if v := table(16); strings.Count(v, "Herdr · alpha") != 1 || !strings.Contains(v, "Herdr · beta") || !strings.Contains(v, "Other sessions") || !strings.Contains(v, "1/7") {
		t.Fatal(v)
	}
	for i, r := range rows {
		m.cursor = i
		for h := 4; h <= 16; h++ {
			v := table(h)
			if !strings.Contains(v, groupTitle(r)) || strings.Count(v, "› ") != 1 || strings.Count(v, "\n") != h-1 {
				t.Fatalf("cursor %d height %d\n%s", i, h, v)
			}
			for _, line := range strings.Split(v, "\n") {
				if strings.Contains(line, "› ") && !strings.Contains(line, r.ID) {
					t.Fatalf("wrong selection for %s: %s", r.ID, line)
				}
			}
		}
	}
	m.cursor, m.filter = 0, usage.Codex
	if r := m.rows(); len(r) != 2 || r[0].ID != "beta1" || r[1].ID != "alpha2" {
		t.Fatal(r)
	}
	m.filter, m.history = "", true
	if r := m.rows(); len(r) != 8 || r[7].ID != "past" {
		t.Fatal(r)
	}
}
