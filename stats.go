package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

var ranges = [...]string{"1h", "6h", "24h", "7d"}
var periods = [...]time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

type collector struct {
	logs logReader
	agy  agyReader
}

type account struct {
	Provider, Tier, Model string
	Short, Weekly         *Limit
	Open, Saved           int
	Days                  [7]int64
	Hours                 [7][24]int64
	Events                []Event
	HasData               bool
}

type sessionRow struct {
	Session
	Usage    Tokens
	Children int
	Recent   [12]int64 // five-minute bins over the last hour
}

type snapshot struct {
	At       time.Time
	Accounts [3]account
	Rows     []sessionRow
	Warnings []string
}

func (c *collector) scan(cfg config) snapshot {
	var result snapshot
	p := cfg.Paths
	var sessions []Session
	add := func(name string, read func(string) ([]Session, error), root string) {
		list, err := read(root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			result.Warnings = append(result.Warnings, name+" logs: "+err.Error())
		}
		sessions = append(sessions, list...)
	}
	add(claude, c.logs.readClaude, p.Claude)
	add(codex, c.logs.readCodex, p.Codex)
	add(agy, c.agy.readAgy, p.Agy)
	sessions = markHosts(sessions, p.Herdr, p.Claude, p.Codex, p.Agy)
	result.At = time.Now()
	for i, name := range providers {
		a := &result.Accounts[i]
		a.Provider = name
		if err := a.readLimits(filepath.Join(p.Usage, name+".json")); err != nil && !os.IsNotExist(err) {
			result.Warnings = append(result.Warnings, name+" quotas: "+err.Error())
		}
	}
	result.aggregate(sessions)
	return result
}

// Omarchy stores fractions used, while Codex logs store percentages.
// Accept only the two general account windows, excluding model-specific limits.
func (a *account) readLimits(path string) error {
	var record struct {
		TierLabel       string
		UpdatedAt       time.Time
		LimitsFetchedAt int64
		LimitsStale     bool
		Limits          []struct {
			Label    string
			Percent  *float64
			ResetsAt string
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return err
	}
	a.Tier = record.TierLabel
	at := record.UpdatedAt
	if record.LimitsFetchedAt > 0 {
		at = time.UnixMilli(record.LimitsFetchedAt)
	}
	for _, v := range record.Limits {
		if v.Percent == nil || *v.Percent < 0 {
			continue
		}
		reset, _ := time.Parse(time.RFC3339, v.ResetsAt)
		l := &Limit{Used: *v.Percent, At: at, Reset: reset, Stale: record.LimitsStale}
		switch strings.ToLower(strings.Split(v.Label, " (")[0]) {
		case "session":
			a.Short = l
		case "weekly":
			a.Weekly = l
		}
	}
	return nil
}

func newer(a, b *Limit) *Limit {
	if b != nil && (a == nil || b.At.After(a.At)) {
		return b
	}
	return a
}

func (s Session) key() hostKey { return hostKey{s.Provider, s.ID} }

func (s Session) rank() int {
	switch {
	case s.Live:
		return 2
	case s.Saved:
		return 1
	default:
		return 0
	}
}

// Fold child usage into its root exactly once. Keep session context and
// current model specific to the root, even when a child used another model.
func (s *snapshot) aggregate(sessions []Session) {
	byID := make(map[hostKey]Session, len(sessions))
	for _, v := range sessions {
		byID[v.key()] = v
	}
	now := s.At
	starts := [7]time.Time{}
	for i := range starts {
		date := now.AddDate(0, 0, i-6)
		starts[i] = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
	}
	cutoff := now.Add(-periods[3])
	rows := map[hostKey]*sessionRow{}
	for _, v := range sessions {
		idx := slices.Index(providers[:], v.Provider)
		if idx < 0 {
			continue
		}
		a := &s.Accounts[idx]
		a.Short = newer(a.Short, v.Short)
		a.Weekly = newer(a.Weekly, v.Weekly)
		root := v
		for depth := 0; root.Parent != "" && depth < 32; depth++ {
			parent, ok := byID[hostKey{v.Provider, root.Parent}]
			if !ok || parent.ID == root.ID {
				break
			}
			root = parent
		}
		r := rows[root.key()]
		if r == nil {
			root.Events = nil
			r = &sessionRow{Session: root}
			rows[root.key()] = r
		}
		if v.ID != root.ID {
			r.Children++
			if v.Last.After(r.Last) {
				r.Last = v.Last
			}
		}
		for _, e := range v.Events {
			r.Usage.Add(e.Tokens)
			a.HasData = true
			if e.At.Before(cutoff) || e.At.After(now) {
				continue
			}
			a.Events = append(a.Events, e)
			if elapsed := now.Sub(e.At); elapsed < time.Hour {
				r.Recent[11-int(elapsed/(5*time.Minute))] += e.Total()
			}
			for i := 6; i >= 0; i-- {
				if !e.At.Before(starts[i]) {
					a.Days[i] += e.Total()
					a.Hours[i][e.At.In(now.Location()).Hour()] += e.Total()
					break
				}
			}
		}
	}
	for _, r := range rows {
		s.Rows = append(s.Rows, *r)
	}
	sort.Slice(s.Rows, func(i, j int) bool {
		x, y := s.Rows[i], s.Rows[j]
		if x.rank() != y.rank() {
			return x.rank() > y.rank()
		}
		if !x.Last.Equal(y.Last) {
			return x.Last.After(y.Last)
		}
		return x.ID < y.ID
	})
	for _, r := range s.Rows {
		a := &s.Accounts[slices.Index(providers[:], r.Provider)]
		if r.Live {
			a.Open++
		} else if r.Saved {
			a.Saved++
		}
		if r.Model != "" && a.Model == "" && (r.Live || a.Open == 0 && (r.Saved || a.Saved == 0)) {
			a.Model = r.Model
		}
	}
}

type series struct {
	Bars   [][3]int64
	Sums   [3]int64
	Total  Tokens
	Peak   int64
	Approx bool
}

// Use actual timestamped usage in fixed-width time bins. No interpolation
// between requests, including during idle periods.
func (s *snapshot) series(span time.Duration, width int, filter string) series {
	plot := series{Bars: make([][3]int64, width)}
	start := s.At.Add(-span)
	for i, a := range s.Accounts {
		if filter != "" && a.Provider != filter {
			continue
		}
		for _, e := range a.Events {
			if e.At.Before(start) || e.At.After(s.At) {
				continue
			}
			x := min(width-1, int(float64(e.At.Sub(start))/float64(span)*float64(width)))
			plot.Bars[x][i] += e.Total()
			plot.Sums[i] += e.Total()
			plot.Total.Add(e.Tokens)
			plot.Approx = plot.Approx || e.EstimatedTime
		}
	}
	for _, b := range plot.Bars {
		plot.Peak = max(plot.Peak, b[0]+b[1]+b[2])
	}
	return plot
}

func (l *Limit) expired(now time.Time) bool {
	return l != nil && !l.Reset.IsZero() && !l.Reset.After(now)
}

func (a account) quotaAge(now time.Time, staleMinutes int) (string, bool) {
	oldest := a.Short
	if oldest == nil || a.Weekly != nil && a.Weekly.At.Before(oldest.At) {
		oldest = a.Weekly
	}
	if oldest == nil {
		return "no quotas", false
	}
	stale := (a.Short != nil && a.Short.Stale) || (a.Weekly != nil && a.Weekly.Stale) || oldest.At.IsZero() || now.Sub(oldest.At) > time.Duration(staleMinutes)*time.Minute
	if oldest.At.IsZero() {
		return "age unknown", stale
	}
	return fmt.Sprintf("caps %s", age(now, oldest.At)), stale
}
