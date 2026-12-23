package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"agentui/internal/config"
	"agentui/internal/sources"
	"agentui/internal/tui"
	"agentui/internal/usage"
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
	cfg, warning, err := config.Load(*path, home)
	if err != nil {
		return err
	}
	var collector sources.Collector
	m := tui.New(cfg, warning, func() usage.Snapshot {
		return collector.Scan(cfg.Paths)
	})
	if *once {
		frame, problems := m.Snapshot(min(1000, *width), min(500, *height))
		for _, problem := range problems {
			fmt.Fprintln(os.Stderr, problem)
		}
		fmt.Println(frame)
		return nil
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}
