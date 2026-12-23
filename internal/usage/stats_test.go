package usage

import (
	"testing"
	"time"
)

func TestAggregateAndSeries(t *testing.T) {
	now := time.Date(2026, 1, 7, 0, 10, 0, 0, time.FixedZone("local", 3600))
	s := Snapshot{At: now}
	for _, provider := range []string{Claude, Codex, Agy} {
		s.Accounts = append(s.Accounts, Account{Provider: provider})
	}
	s.Accounts[1].Weekly = &Limit{Used: .33, At: now.Add(-10 * time.Minute)}
	s.Aggregate([]Session{
		{ID: "first", Provider: Claude, Model: "opus", Host: "Rex", Live: true, Dir: "/a/project", Last: now,
			Events: []Event{{At: now, Tokens: Tokens{Input: 20, Read: 100, Output: 10}}}},
		{ID: "second", Provider: Codex, Model: "gpt", Dir: "/b/project", Live: true, Host: "Herdr", Pane: "w1:p2", Last: now.Add(-time.Minute), Weekly: &Limit{Used: .36, At: now},
			ContextUsed: 400, ContextMax: 1000, Events: []Event{{At: now.Add(-time.Hour), Tokens: Tokens{Input: 50}}}},
		{ID: "worker", Provider: Codex, Parent: "second", Model: "different", Events: []Event{{At: now.Add(-time.Minute), Tokens: Tokens{Output: 12}}}},
		{ID: "nested", Provider: Codex, Parent: "worker", Events: []Event{{At: now.Add(-time.Minute), Tokens: Tokens{Read: 34}}}},
		{ID: "first", Provider: Agy, Model: "gemini", Saved: true, Last: now.Add(-time.Hour), Events: []Event{{At: now.Add(-time.Hour - time.Second), Tokens: Tokens{Write: 4}}}},
		{ID: "old", Provider: Claude, Model: "old", Last: now.Add(-14 * 24 * time.Hour), Events: []Event{{At: now.Add(-14 * 24 * time.Hour), Tokens: Tokens{Read: 44}}}},
	})
	if len(s.Rows) != 4 {
		t.Fatalf("rows: %v", s.Rows)
	}
	r := s.Rows[1]
	if r.Usage.Total() != 96 || r.Children != 2 || r.Model != "gpt" || r.ContextUsed != 400 || r.Recent[11] != 46 {
		t.Fatal(r)
	}
	if s.Accounts[1].Weekly.Used != .36 || s.Accounts[1].Short != nil {
		t.Fatal("limit precedence")
	}
	if s.Accounts[1].Days[5] != 50 || s.Accounts[1].Days[6] != 46 {
		t.Fatal("local date boundary", s.Accounts[1].Days)
	}
	p := s.Series(time.Hour, 12, "")
	if p.Total.Total() != 226 || p.Peak != 176 || p.Bars[0][1] != 50 || p.Bars[11][0] != 130 || p.Sums != (Bins{130, 96, 0}) {
		t.Fatal(p)
	}
	if s.Series(7*24*time.Hour, 1, Agy).Total.Total() != 4 {
		t.Fatal("wrong filtered total")
	}
	if p := s.Series(time.Hour, 20, Agy); p.Peak != 0 || p.Total.Total() != 0 {
		t.Fatal(p)
	}
}
