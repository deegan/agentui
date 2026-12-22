package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "agentui:", err)
		os.Exit(1)
	}
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := flag.String("config", filepath.Join(home, ".config/agentui/config.json"), "JSON configuration file")
	once := flag.Bool("snapshot", false, "print a single dashboard and exit")
	width := flag.Int("width", 120, "snapshot columns")
	height := flag.Int("height", 36, "snapshot lines")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unknown argument %q (try --help)", flag.Arg(0))
	}
	cfg, warning, err := loadConfig(*path, home)
	if err != nil {
		return err
	}
	m := newModel(cfg)
	m.warning = warning
	if *once {
		m.width, m.height = min(1000, *width), min(500, *height)
		m.data = m.source.scan(cfg)
		for _, problem := range m.warnings() {
			fmt.Fprintln(os.Stderr, clean(problem))
		}
		fmt.Println(m.View())
		return nil
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

type model struct {
	cfg                                  config
	source                               *collector
	data                                 snapshot
	width, height, period, cursor        int
	filter, warning                      string
	history, paused, details, help, busy bool
	generation                           int
	weekToggle                           bool
	openCodeView                         bool
	modelOffset                          int
}

type tick int

func newModel(c config) model {
	return model{cfg: c, source: &collector{}, period: slices.Index(ranges[:], c.Range), history: c.History, busy: true}
}

func (m model) warnings() []string {
	if m.warning != "" {
		return append([]string{m.warning}, m.data.Warnings...)
	}
	return m.data.Warnings
}

func (m model) rows() []sessionRow {
	rows := make([]sessionRow, 0, len(m.data.Rows))
	for _, r := range m.data.Rows {
		if m.filter != "" && r.Provider != m.filter {
			continue
		}
		if m.history || r.Live || r.Saved || m.data.At.Sub(r.Last) <= 15*time.Minute {
			rows = append(rows, r)
		}
	}
	return rows
}

func (m model) selected() (sessionRow, bool) {
	rows := m.rows()
	if m.cursor >= len(rows) {
		return sessionRow{}, false
	}
	return rows[m.cursor], true
}

func (m model) Init() tea.Cmd {
	return func() tea.Msg { return m.source.scan(m.cfg) }
}

// Schedule the next poll only after a read completes. A manual refresh
// invalidates the outstanding timer and never races the incremental readers.
func (m *model) refresh() tea.Cmd {
	if m.busy {
		return nil
	}
	m.busy = true
	m.generation++
	return m.Init()
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case snapshot:
		prev, ok := m.selected()
		m.data, m.busy = msg, false
		if !m.data.hasOpenCode() {
			m.openCodeView = false
			if m.filter == opencode {
				m.filter = ""
			}
		}
		rows := m.rows()
		m.cursor = 0
		if ok {
			for i, r := range rows {
				if r.key() == prev.key() {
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
		if key == "o" && m.data.hasOpenCode() {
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
				m.period = (m.period + 1) % len(ranges)
			} else {
				m.period = (m.period + len(ranges) - 1) % len(ranges)
			}
		case "0", "1", "2", "3", "4":
			if key == "4" && !m.data.hasOpenCode() {
				return m, nil
			}
			name := ""
			if key != "0" {
				name = providers[key[0]-'1']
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
