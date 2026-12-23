package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentui/internal/usage"
)

func writeLog(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeUsageIncremental(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects", "-project", "session.jsonl")
	row := `{"type":"assistant","sessionId":"sid","timestamp":"2026-01-02T03:04:05Z","cwd":"/project","requestId":"req","message":{"id":"m1","model":"opus","usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":3,"cache_read_input_tokens":2}}}`
	next := strings.Replace(row, "m1", "m2", 1)
	writeLog(t, path, "bad line\n"+strings.Repeat("x", 130000)+"\n"+row+"\n"+row+"\n"+next[:80])
	var l logReader
	read := func() usage.Session {
		sessions, err := l.readClaude(root)
		if err != nil || len(sessions) != 1 {
			t.Fatalf("sessions=%v err=%v", sessions, err)
		}
		return sessions[0]
	}
	s := read()
	if s.ID != "sid" || s.Dir != "/project" || s.Model != "opus" || len(s.Events) != 1 || s.Events[0].Tokens != (usage.Tokens{Input: 10, Output: 5, Write: 3, Read: 2}) || s.ContextUsed != 20 {
		t.Fatalf("first: %+v", s)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(next[80:] + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if len(read().Events) != 2 || len(read().Events) != 2 {
		t.Fatal("append or repeat read miscounted tokens")
	}
	writeLog(t, path, strings.Replace(row, `"sessionId"`, `"agentId":"child","sessionId"`, 1))
	if s = read(); s.ID != "child" || s.Parent != "sid" || len(s.Events) != 1 {
		t.Fatalf("after truncation: %+v", s)
	}
}

func TestCodexRollout(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "sessions", "2026", "01", "rollout.jsonl"), `{"type":"session_meta","payload":{"id":"child","parent_thread_id":"root","cwd":"/here","subagent_history_start_ordinal":3}}
{"type":"session_meta","payload":{"id":"root","cwd":"/elsewhere"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":5000}}}}
{"type":"turn_context","payload":{"model":"gpt"}}
{"type":"token_usage_record","payload":{"thread_id":"root","usage":{"input_tokens":100}}}
{"type":"token_usage_record","payload":{"thread_id":"child","response_id":"r","usage":{"input_tokens":100,"cached_input_tokens":80,"cache_write_input_tokens":5,"output_tokens":25,"reasoning_output_tokens":3}}}
{"type":"token_usage_record","payload":{"thread_id":"child","response_id":"r","usage":{"input_tokens":100}}}
{"type":"event_msg","timestamp":"2026-01-02T03:04:05Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100,"output_tokens":25,"total_tokens":125},"model_context_window":25000},"rate_limits":{"primary":{"used_percent":39,"window_minutes":10080,"resets_at":1798357671},"secondary":{"used_percent":0,"window_minutes":300}}}}
{"type":"event_msg","timestamp":"2026-01-02T03:04:06Z","payload":{"type":"task_complete"}}
`)
	var l logReader
	sessions, err := l.readCodex(root)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions=%v err=%v", sessions, err)
	}
	s := sessions[0]
	if s.ID != "child" || s.Parent != "root" || s.Dir != "/here" || s.Model != "gpt" || s.Status != "idle" || len(s.Events) != 1 || s.Events[0].Tokens != (usage.Tokens{Input: 15, Output: 25, Read: 80, Write: 5}) || s.ContextUsed != 125 || s.ContextMax != 25000 {
		t.Fatalf("rollout: %+v", s)
	}
	if s.Short == nil || s.Short.Used != 0 || s.Weekly == nil || s.Weekly.Used != .39 || s.Weekly.Reset.Unix() != 1798357671 || s.Weekly.At.Second() != 5 {
		t.Fatalf("limits: %+v %+v", s.Short, s.Weekly)
	}
}

func TestCodexLegacyTokenCount(t *testing.T) {
	root := t.TempDir()
	row := `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":7,"cached_input_tokens":6,"output_tokens":3},"total_token_usage":{"total_tokens":10}}}}
`
	writeLog(t, filepath.Join(root, "sessions", "rollout.jsonl"), `{"type":"session_meta","payload":{"id":"child","source":{"subagent":{"thread_spawn":{"parent_thread_id":"root"}}}}}
`+row+row)
	var l logReader
	s, err := l.readCodex(root)
	if err != nil || len(s) != 1 || s[0].Parent != "root" || len(s[0].Events) != 1 || s[0].Events[0].Total() != 10 {
		t.Fatalf("sessions=%v err=%v", s, err)
	}
}

func TestCodexSnapshotDelta(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "sessions", "rollout.jsonl"), `{"type":"session_meta","payload":{"id":"root","source":"cli"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":8,"cached_input_tokens":4,"output_tokens":2}}}}
{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":13,"cached_input_tokens":7,"output_tokens":3}}}}
`)
	var l logReader
	s, err := l.readCodex(root)
	if err != nil || len(s) != 1 || len(s[0].Events) != 2 || s[0].Events[1].Tokens != (usage.Tokens{Input: 2, Read: 3, Output: 1}) {
		t.Fatalf("sessions=%v err=%v", s, err)
	}
}

func TestClaudeCostsSubtractEarlierRepliesAndChildren(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "projects", "project")
	writeLog(t, filepath.Join(path, "parent.jsonl"), `{"type":"assistant","sessionId":"parent","timestamp":"2026-01-02T03:04:00Z","message":{"id":"a","usage":{"input_tokens":10,"output_tokens":5}}}
{"type":"system","timestamp":"2026-01-02T03:04:02Z"}
{"type":"cost-state","sessionId":"parent","startTime":123,"modelUsage":{"opus":{"inputTokens":12,"outputTokens":5,"cacheReadInputTokens":5},"haiku":{"cacheCreationInputTokens":9}}}
{"type":"cost-state","sessionId":"parent","startTime":123,"modelUsage":{"opus":{"inputTokens":12,"outputTokens":5,"cacheReadInputTokens":5},"haiku":{"cacheCreationInputTokens":9}}}
{"type":"assistant","sessionId":"parent","timestamp":"2026-01-02T03:04:03Z","message":{"id":"b","usage":{"input_tokens":4}}}
`)
	writeLog(t, filepath.Join(path, "parent", "subagents", "child.jsonl"), `{"type":"assistant","sessionId":"parent","agentId":"child","timestamp":"2026-01-02T03:04:01Z","message":{"id":"c","usage":{"cache_read_input_tokens":3}}}
`)
	writeLog(t, filepath.Join(path, "fork.jsonl"), `{"type":"assistant","sessionId":"fork","timestamp":"2026-01-02T03:04:00Z","message":{"id":"a","usage":{"input_tokens":10,"output_tokens":5}}}
{"type":"user","sessionId":"fork","timestamp":"2026-01-02T03:04:04Z"}
{"type":"cost-state","sessionId":"fork","startTime":123,"modelUsage":{"opus":{"inputTokens":16,"outputTokens":8,"cacheReadInputTokens":5,"cacheCreationInputTokens":9}}}
`)
	var l logReader
	for range 2 {
		sessions, err := l.readClaude(root)
		if err != nil || len(sessions) != 3 {
			t.Fatalf("sessions=%v err=%v", sessions, err)
		}
		var total usage.Tokens
		extras := make(map[string]usage.Event)
		for _, s := range sessions {
			for _, e := range s.Events {
				total.Add(e.Tokens)
				if e.EstimatedTime {
					extras[s.ID] = e
				}
			}
		}
		if total != (usage.Tokens{Input: 16, Output: 8, Read: 5, Write: 9}) || len(extras) != 2 {
			t.Fatalf("total=%+v extras=%+v", total, extras)
		}
		if e := extras["parent"]; e.At.Second() != 2 || e.Tokens != (usage.Tokens{Input: 2, Read: 2, Write: 9}) {
			t.Fatalf("parent residual: %+v", e)
		}
		if e := extras["fork"]; e.At.Second() != 4 || e.Tokens != (usage.Tokens{Output: 3}) {
			t.Fatalf("fork residual: %+v", e)
		}
	}
}

func TestCodexResumedAfterFormatChange(t *testing.T) {
	root := t.TempDir()
	writeLog(t, filepath.Join(root, "sessions", "resume.jsonl"), `{"type":"session_meta","payload":{"id":"root"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":10,"output_tokens":5}}}}
{"type":"token_usage_record","payload":{"thread_id":"root","response_id":"new","usage":{"input_tokens":20,"output_tokens":7}}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":20,"output_tokens":7}}}}
`)
	var l logReader
	s, err := l.readCodex(root)
	if err != nil || len(s) != 1 || len(s[0].Events) != 2 || s[0].Events[0].Total() != 15 || s[0].Events[1].Total() != 27 {
		t.Fatalf("mixed rollout: %+v, %v", s, err)
	}
}
