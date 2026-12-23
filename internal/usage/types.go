// Package usage models agent activity and aggregates it for the dashboard.
package usage

import "time"

const (
	Claude   = "claude"
	Codex    = "codex"
	Agy      = "agy"
	OpenCode = "opencode"
)

// Providers defines the order of the cards, filter keys and chart columns.
var Providers = [...]string{Claude, Codex, Agy, OpenCode}

// Tokens counts each token once. Input excludes cache reads and writes.
// Output includes reasoning where the provider reports it.
type Tokens struct {
	Input, Output, Read, Write int64
}

func (t Tokens) Total() int64 { return t.Input + t.Output + t.Read + t.Write }

func (t *Tokens) Add(u Tokens) {
	t.Input += u.Input
	t.Output += u.Output
	t.Read += u.Read
	t.Write += u.Write
}

type Event struct {
	EstimatedTime bool
	At            time.Time
	Tokens
}

type Limit struct {
	Used  float64 // fraction of quota used, 0 to 1
	Reset time.Time
	At    time.Time // time of observation
	Stale bool
}

type Session struct {
	Provider, ID, Parent, Dir, Model string
	Host, Pane, Name, Status         string // e.g. "Herdr", "1:p2", "idle"
	HerdrSession, HerdrLabel         string
	PID                              int
	Live, Saved                      bool
	PaneOnly                         bool // Herdr saved the pane without a conversation ID
	Last                             time.Time
	Events                           []Event
	ContextUsed, ContextMax          int64
	Short, Weekly                    *Limit
}

// A configured default and a list of choices describe different things.
// Neither is evidence that a session has used a model.
type OpenCodeConfig struct {
	Found             bool
	Model             string
	Providers, Models []string
	Context           map[string]int64
}
