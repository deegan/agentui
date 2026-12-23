package sources

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentui/internal/config"
	"agentui/internal/usage"
)

func TestLimits(t *testing.T) {
	var a usage.Account
	path := filepath.Join(t.TempDir(), "claude.json")
	data := `{"limitsFetchedAt":1770000000000,"limits":[
	{"label":"Session (5-hour)","percent":0,"resetsAt":"2026-02-02T03:00:00+00:00"},
	{"label":"Weekly (7-day)","percent":0.559},
	{"label":"Opus Weekly","percent":0.49},
	{"label":"Weekly (7-day)","percent":null}
	]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := readLimits(&a, path); err != nil {
		t.Fatal(err)
	}
	if a.Short == nil || a.Short.Used != 0 || a.Weekly == nil || a.Weekly.Used != .559 || a.Short.Reset.IsZero() {
		t.Fatal(a)
	}
	now := a.Short.At.Add(time.Minute)
	if _, stale := a.QuotaStatus(now, 20); stale {
		t.Fatal("fresh reading stale")
	}
	a.Weekly.At = now.Add(-time.Hour)
	if _, stale := a.QuotaStatus(now, 20); !stale {
		t.Fatal("old weekly reading reported as fresh")
	}
	a.Weekly.At = now
	a.Short.Stale = true
	if _, stale := a.QuotaStatus(now, 20); !stale {
		t.Fatal("explicitly stale reading reported as fresh")
	}
	if !a.Short.Expired(a.Short.Reset) || a.Weekly.Expired(now) {
		t.Fatal("expiration")
	}
}

func TestLocalCollector(t *testing.T) {
	root := t.TempDir()
	paths := config.Paths{Claude: filepath.Join(root, "claude"), Codex: filepath.Join(root, "codex"), Agy: root, Herdr: filepath.Join(root, "herdr.json"), Usage: root}
	writeLog(t, paths.Herdr, `{"workspaces":[{"id":"w1","public_pane_numbers":{"foo":2},"tabs":[{"panes":{"foo":{"agent_name":"test","agent_session":{"agent":"codex","kind":"id","value":"x"}}}}]}]}`)
	writeLog(t, filepath.Join(paths.Usage, "codex.json"), `{"limits":[{"label":"Weekly (7-day)","percent":0.45}]}`)
	writeLog(t, filepath.Join(paths.Usage, "claude.json"), "{malformed")
	writeLog(t, filepath.Join(paths.Codex, "sessions", "one.jsonl"), `{"type":"session_meta","payload":{"id":"x"}}
{"type":"turn_context","payload":{"model":"gpt"}}
{"type":"token_usage_record","payload":{"response_id":"r","usage":{"input_tokens":10,"output_tokens":2}}}
`)
	var src Collector
	for i := 0; i < 2; i++ {
		s := src.Scan(paths)
		if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "claude") {
			t.Fatal(s.Warnings)
		}
		if s.Accounts[1].Weekly.Used != .45 || s.Accounts[1].Model != "gpt" {
			t.Fatal(s.Accounts[1])
		}
		found := false
		for _, r := range s.Rows {
			if r.ID == "x" && r.Host == "Herdr" && r.Name == "test" && r.Usage.Total() == 12 {
				found = true
			}
		}
		if !found {
			t.Fatal("missing session")
		}
	}
}

func TestOpenCodeDetectionAndUsage(t *testing.T) {
	openCodeEnv(t)
	t.Setenv("OPENCODE_DISABLE_PROJECT_CONFIG", "1")
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root+"/state")
	t.Setenv("XDG_DATA_HOME", root+"/data")
	t.Setenv("XDG_CONFIG_HOME", root+"/config")
	t.Setenv("OPENCODE_DB", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	var paths config.Paths
	paths.Resolve(root)
	usageFile := filepath.Join(paths.Usage, "opencode.json")
	writeLog(t, usageFile, `{"ready":false,"limits":[],"todayTotalTokens":0}`)
	var src Collector
	// Test the empty record separately from /proc on hosts running OpenCode.
	base := src.Scan(paths)
	if base.HasOpenCode() && !base.OpenCode.Found {
		found := false
		for _, r := range base.Rows {
			found = found || r.Provider == usage.OpenCode
		}
		if !found {
			t.Fatal("empty report activated OpenCode")
		}
	}
	writeLog(t, paths.OpenCodeConfig+"/opencode.jsonc", `{"model":"ollama/local","provider":{"ollama":{"models":{"test":{}}},"cloud":{"models":{"other":{"limit":{"context":4096}}}}}}`)
	s := src.Scan(paths)
	if !s.HasOpenCode() || s.OpenCode.Model != "ollama/local" {
		t.Fatal(s.OpenCode)
	}
	writeLog(t, usageFile, `{"tierLabel":"Go","todayTotalTokens":50000,"limits":[{"label":"Rolling (5h)","percent":0.55},{"label":"Weekly (7-day)","percent":0.71},{"label":"Monthly","percent":0.91}]}`)
	now := time.Now().UnixMilli()
	writeLog(t, paths.OpenCode+"/storage/message/one/oc.json", fmt.Sprintf(`{"id":"test","role":"assistant","modelID":"other","providerID":"cloud","time":{"created":%d},"tokens":{"input":10,"output":2,"reasoning":3,"cache":{"read":6,"write":2}}}`, now))
	s = src.Scan(paths)
	a := s.Accounts[3]
	if a.Short == nil || a.Short.Used != .55 || a.Weekly == nil || a.Weekly.Used != .71 || a.Monthly == nil || a.Monthly.Used != .91 {
		t.Fatal(a)
	}
	contextOK := false
	for _, r := range s.Rows {
		if r.Provider == usage.OpenCode && r.ID == "one" {
			contextOK = r.ContextMax == 4096 && r.ContextUsed == 23
		}
	}
	if !contextOK {
		t.Fatal("configured context limit missing from OpenCode session")
	}
	p := s.Series(time.Hour, 10, usage.OpenCode)
	if p.Total.Total() != 23 || p.Peak != 23 || p.Sums[3] != 23 || a.Days[6] != 23 {
		t.Fatal(p)
	}
}
