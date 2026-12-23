package usage

import (
	"slices"
	"sort"
	"time"
)

var Ranges = [...]string{"1h", "6h", "24h", "7d"}
var Periods = [...]time.Duration{time.Hour, 6 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

type Account struct {
	Provider, Tier, Model  string
	Short, Weekly, Monthly *Limit
	Open, Saved            int
	Days                   [7]int64
	Hours                  [7][24]int64
	Events                 []Event
	HasData                bool
}

type SessionRow struct {
	Session
	Usage    Tokens
	Children int
	Recent   [12]int64 // five-minute bins over the last hour
}

type Snapshot struct {
	At       time.Time
	Accounts []Account
	OpenCode OpenCodeConfig
	Rows     []SessionRow
	Warnings []string
}

func newer(a, b *Limit) *Limit {
	if b != nil && (a == nil || b.At.After(a.At)) {
		return b
	}
	return a
}

type SessionKey struct{ Provider, ID string }

func (s Session) Key() SessionKey { return SessionKey{s.Provider, s.ID} }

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

// Aggregate folds child usage into its root exactly once. Keep session context and
// current model specific to the root, even when a child used another model.
func (s *Snapshot) Aggregate(sessions []Session) {
	byID := make(map[SessionKey]Session, len(sessions))
	for _, v := range sessions {
		byID[v.Key()] = v
	}
	now := s.At
	starts := [7]time.Time{}
	for i := range starts {
		date := now.AddDate(0, 0, i-6)
		starts[i] = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
	}
	cutoff := now.Add(-Periods[3])
	rows := map[SessionKey]*SessionRow{}
	for _, v := range sessions {
		idx := slices.Index(Providers[:], v.Provider)
		if idx < 0 || idx >= len(s.Accounts) {
			continue
		}
		a := &s.Accounts[idx]
		a.Short = newer(a.Short, v.Short)
		a.Weekly = newer(a.Weekly, v.Weekly)
		root := v
		for depth := 0; root.Parent != "" && depth < 32; depth++ {
			parent, ok := byID[SessionKey{v.Provider, root.Parent}]
			if !ok || parent.ID == root.ID {
				break
			}
			root = parent
		}
		r := rows[root.Key()]
		if r == nil {
			root.Events = nil
			r = &SessionRow{Session: root}
			rows[root.Key()] = r
		}
		if r.Provider == OpenCode && r.ContextMax == 0 && r.ContextUsed > 0 {
			r.ContextMax = s.OpenCode.Context[r.Model]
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
		a := &s.Accounts[slices.Index(Providers[:], r.Provider)]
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

type Bins [len(Providers)]int64

func (b Bins) Total() int64 {
	var n int64
	for _, v := range b {
		n += v
	}
	return n
}

type Series struct {
	Bars   []Bins
	Sums   Bins
	Total  Tokens
	Peak   int64
	Approx bool
}

// Series uses actual timestamped usage in fixed-width time bins. No interpolation
// between requests, including during idle periods.
func (s *Snapshot) Series(span time.Duration, width int, filter string) Series {
	plot := Series{Bars: make([]Bins, width)}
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
		plot.Peak = max(plot.Peak, b.Total())
	}
	return plot
}

func (l *Limit) Expired(now time.Time) bool {
	return l != nil && !l.Reset.IsZero() && !l.Reset.After(now)
}

// QuotaStatus returns the oldest available sample and whether any sample is stale.
func (a Account) QuotaStatus(now time.Time, staleMinutes int) (*Limit, bool) {
	var oldest *Limit
	stale := false
	for _, l := range []*Limit{a.Short, a.Weekly, a.Monthly} {
		if l == nil {
			continue
		}
		if oldest == nil || l.At.Before(oldest.At) {
			oldest = l
		}
		stale = stale || l.Stale || l.Expired(now) || l.At.IsZero() || now.Sub(l.At) > time.Duration(staleMinutes)*time.Minute
	}
	return oldest, stale
}

// Optional providers are appended after the three permanent panels.
func (s Snapshot) HasOpenCode() bool {
	return len(s.Accounts) == len(Providers)
}
