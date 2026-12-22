package main

import (
	"path/filepath"
	"testing"
)

func TestSessionsWithoutProc(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	writeLog(t, filepath.Join(root, "sessions", "21.json"), `{"pid":21,"sessionId":"a","kind":"interactive","cwd":"project"}`)
	writeLog(t, filepath.Join(root, "thread-writer-locks", "stale.lock"), "")
	writeLog(t, filepath.Join(root, "opencode/latest/tui/tabs.json"), `{"global":{"tabs":[{"sessionID":"tab"}]}}`)
	herdr := filepath.Join(root, "herdr.json")
	writeLog(t, herdr, `{"workspaces":[{"id":"w1","public_pane_numbers":{"foo":2},"tabs":[{"panes":{"foo":{"agent_session":{"agent":"codex","kind":"id","value":"c"}}}}]}]}`)
	rows := []Session{{Provider: opencode, ID: "tab"}}
	markOpenCodeTabs(rows)
	rows = discoverHosts(rows, herdr, root, root, root, filepath.Join(root, "missing"))
	if len(rows) != 3 || rows[0].ID != "tab" || rows[1].Host != "Herdr" || rows[1].Pane != "w1:p2" ||
		rows[2].ID != "a" || rows[2].Dir != "project" {
		t.Fatalf("unexpected sessions without procfs: %+v", rows)
	}
	for _, row := range rows {
		if row.Live || !row.Saved || row.PID != 0 {
			t.Fatalf("unverified session reported as live: %+v", row)
		}
	}
}
