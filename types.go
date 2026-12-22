package main

import "time"

const (
	claude   = "claude"
	codex    = "codex"
	agy      = "agy"
	opencode = "opencode"
)

var providers = [...]string{claude, codex, agy, opencode}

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
	PID                              int
	Live, Saved                      bool
	Last                             time.Time
	Events                           []Event
	ContextUsed, ContextMax          int64
	Short, Weekly                    *Limit
}
