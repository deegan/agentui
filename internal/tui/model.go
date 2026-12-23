// Package tui renders AgentUI and handles keyboard input and refreshes.
package tui

import (
	"slices"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"agentui/internal/config"
	"agentui/internal/usage"
)

// Model holds the dashboard state for an interactive session or one snapshot.
type Model struct {
	cfg                                  config.Config
	scan                                 func() usage.Snapshot
	data                                 usage.Snapshot
	width, height, period, cursor        int
	filter, warning                      string
	history, paused, details, help, busy bool
	generation                           int
	weekToggle                           bool
	openCodeView                         bool
	modelOffset                          int
}

type tick int

// New creates a dashboard that requests a fresh snapshot through scan.
func New(c config.Config, warning string, scan func() usage.Snapshot) Model {
	return Model{
		cfg:     c,
		warning: warning,
		scan:    scan,
		period:  slices.Index(usage.Ranges[:], c.Range),
		history: c.History,
		busy:    true,
	}
}

// Snapshot reads one frame without starting Bubble Tea and returns terminal-safe warnings.
func (m Model) Snapshot(width, height int) (string, []string) {
	m.width, m.height = width, height
	m.data = m.scan()
	var warnings []string
	for _, problem := range m.warnings() {
		warnings = append(warnings, clean(problem))
	}
	return m.View(), warnings
}

func (m Model) warnings() []string {
	if m.warning != "" {
		return append([]string{m.warning}, m.data.Warnings...)
	}
	return m.data.Warnings
}

func (m Model) rows() []usage.SessionRow {
	rows := make([]usage.SessionRow, 0, len(m.data.Rows))
	groups := make(map[string]int)
	for _, r := range m.data.Rows {
		if m.filter != "" && r.Provider != m.filter {
			continue
		}
		if m.history || r.Live || r.Saved || m.data.At.Sub(r.Last) <= 15*time.Minute {
			rows = append(rows, r)
			if r.HerdrSession != "" && groups[r.HerdrSession] == 0 {
				groups[r.HerdrSession] = len(groups) + 1
			}
		}
	}
	// Rank Herdr groups by their first visible member. Keep the existing
	// live/saved/recency order within each group and for the remaining rows.
	if len(groups) > 0 {
		groups[""] = len(groups) + 1
		sort.SliceStable(rows, func(i, j int) bool {
			return groups[rows[i].HerdrSession] < groups[rows[j].HerdrSession]
		})
	}
	return rows
}

func (m Model) selected() (usage.SessionRow, bool) {
	rows := m.rows()
	if m.cursor >= len(rows) {
		return usage.SessionRow{}, false
	}
	return rows[m.cursor], true
}

func (m Model) Init() tea.Cmd {
	return func() tea.Msg { return m.scan() }
}

// Schedule the next poll only after a read completes. A manual refresh
// invalidates the outstanding timer and never races the incremental readers.
func (m *Model) refresh() tea.Cmd {
	if m.busy {
		return nil
	}
	m.busy = true
	m.generation++
	return m.Init()
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case usage.Snapshot:
		prev, ok := m.selected()
		m.data, m.busy = msg, false
		if !m.data.HasOpenCode() {
			m.openCodeView = false
			if m.filter == usage.OpenCode {
				m.filter = ""
			}
		}
		rows := m.rows()
		m.cursor = 0
		if ok {
			for i, r := range rows {
				if r.Key() == prev.Key() {
					m.cursor = i
					break
				}
			}
		}
		if len(rows) == 0 {
			m.details = false
		}
		if !m.paused {
			return m, tea.Tick(time.Duration(m.cfg.Refresh)*time.Second, func(time.Time) tea.Msg { return tick(m.generation) })
		}
	case tick:
		if int(msg) == m.generation && !m.paused {
			cmd := m.refresh()
			return m, cmd
		}
	case tea.KeyMsg:
		key := msg.String()
		if key == "q" || key == "ctrl+c" {
			return m, tea.Quit
		}
		if key == "?" {
			m.help = !m.help
			return m, nil
		}
		if m.help {
			if key == "esc" || key == "enter" {
				m.help = false
			}
			return m, nil
		}
		if key == "o" && m.data.HasOpenCode() {
			m.openCodeView = !m.openCodeView
			m.modelOffset = 0
			return m, nil
		}
		if m.openCodeView {
			last := max(0, len(m.openCodeLines())-(m.height-4))
			switch key {
			case "esc", "enter":
				m.openCodeView = false
			case "j", "down":
				m.modelOffset = min(last, m.modelOffset+1)
			case "k", "up":
				m.modelOffset = max(0, min(last, m.modelOffset)-1)
			case "g", "home":
				m.modelOffset = 0
			case "G", "end":
				m.modelOffset = last
			}
			return m, nil
		}
		switch key {
		case "esc":
			if m.details {
				m.details = false
			} else {
				m.filter, m.cursor = "", 0
			}
		case "enter":
			if _, ok := m.selected(); ok {
				m.details = !m.details
			}
		case "j", "down":
			m.cursor = max(0, min(m.cursor+1, len(m.rows())-1))
		case "k", "up":
			m.cursor = max(0, m.cursor-1)
		case "home", "g":
			m.cursor = 0
		case "end", "G":
			m.cursor = max(0, len(m.rows())-1)
		case "right", "l", "left", "h":
			m.details = false
			if m.height < 40 {
				m.weekToggle = false
			}
			if key == "right" || key == "l" {
				m.period = (m.period + 1) % len(usage.Ranges)
			} else {
				m.period = (m.period + len(usage.Ranges) - 1) % len(usage.Ranges)
			}
		case "0", "1", "2", "3", "4":
			if key == "4" && !m.data.HasOpenCode() {
				return m, nil
			}
			name := ""
			if key != "0" {
				name = usage.Providers[key[0]-'1']
			}
			if m.filter == name {
				name = ""
			}
			m.filter, m.cursor, m.details = name, 0, false
		case "w":
			m.weekToggle = !m.weekToggle
			m.details = false
		case "a", "tab":
			m.history, m.cursor, m.details = !m.history, 0, false
		case " ", "p":
			m.paused = !m.paused
			if !m.paused {
				cmd := m.refresh()
				return m, cmd
			}
		case "r":
			cmd := m.refresh()
			return m, cmd
		}
	}
	return m, nil
}
