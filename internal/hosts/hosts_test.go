package hosts

import (
	"os"
	"path/filepath"
	"testing"

	"agentui/internal/usage"
)

func hostFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionsWithoutProc(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	hostFixture(t, filepath.Join(root, "sessions", "21.json"), `{"pid":21,"sessionId":"a","kind":"interactive","cwd":"project"}`)
	hostFixture(t, filepath.Join(root, "thread-writer-locks", "stale.lock"), "")
	hostFixture(t, filepath.Join(root, "opencode/latest/tui/tabs.json"), `{"global":{"tabs":[{"sessionID":"tab"}]}}`)
	herdr := filepath.Join(root, "herdr.json")
	hostFixture(t, herdr, `{"workspaces":[{"id":"w1","public_pane_numbers":{"foo":2},"tabs":[{"panes":{"foo":{"agent_session":{"agent":"codex","kind":"id","value":"c"}}}}]}]}`)
	rows := []usage.Session{{Provider: usage.OpenCode, ID: "tab"}}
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

func TestNamedHerdrSessions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "session.json")
	// The default file can be absent, and one broken save must not hide another.
	hostFixture(t, filepath.Join(root, "sessions", "broken", "session.json"), "{")
	team := filepath.Join(root, "sessions", "team-a", "session.json")
	hostFixture(t, team, `{"workspaces":[{"id":"w2","custom_name":"Design","public_pane_numbers":{"1":1,"2":2},"tabs":[{"panes":{
		"1":{"agent_name":"designer","managed_agent_kind":"codex","cwd":"/work"},
		"2":{"agent_session":{"agent":"claude","kind":"id","value":"a"}},
		"3":{"cwd":"/work"},
		"4":{"managed_agent_kind":"unknown"}
	}}]},{"id":"w3","tabs":[{"panes":{"1":{"agent_session":{"agent":"agy","kind":"id","value":"b"}}}}]}]}`)
	hostFixture(t, filepath.Join(root, "sessions", "team-b", "session.json"), `{"workspaces":[{"id":"w2","public_pane_numbers":{"1":1},"tabs":[{"panes":{
		"1":{"agent_name":"reviewer","managed_agent_kind":"codex","cwd":"/work"}
	}}]}]}`)
	read := func(file string) []usage.Session {
		return discoverHosts([]usage.Session{{Provider: usage.Claude, ID: "a", Dir: "/log"}}, file, "", "", "", filepath.Join(root, "missing"))
	}
	if got := read(team); len(got) != 3 || got[0].HerdrSession != "team-a" {
		t.Fatal("explicit session path", got)
	}
	rows := read(path)
	if len(rows) != 4 || rows[0].Dir != "/log" || rows[0].Pane != "w2:p2" {
		t.Fatal(rows)
	}
	seen := map[usage.SessionKey]bool{}
	for _, r := range rows {
		if seen[r.Key()] || r.Live || !r.Saved || r.Host != "Herdr" {
			t.Fatal(r)
		}
		seen[r.Key()] = true
		if r.Name == "reviewer" {
			if r.HerdrSession != "team-b" {
				t.Fatal(r)
			}
		} else if r.HerdrSession != "team-a" || r.HerdrLabel != "Design" {
			t.Fatal(r)
		}
	}
}

func TestRexTerminalMarkers(t *testing.T) {
	for _, tc := range []struct{ env, host, pane, session string }{
		{"REX_BLOCK=block:abc-1234abcd", "Rex", "1234abcd", ""},
		{"REX_SESSION=session:abc-abcd1234", "Rex", "abcd1234", ""},
		{"REX_BLOCK=block:abc-1234abcd\x00REX_SESSION=session:abc-abcd1234", "Rex", "1234abcd", ""},
		{"REX_SERVER=outside\x00REX_BLOCK=", "", "", ""},
		{"REX_BLOCK=b\x00HERDR_SESSION=team\x00HERDR_PANE_ID=w2:p1", "Herdr+Rex", "w2:p1", "team"},
		{"REX_BLOCK=b\x00HERDR_SOCKET_PATH=/config/sessions/team/herdr.sock\x00HERDR_PANE_ID=w2:p1", "Herdr+Rex", "w2:p1", "team"},
	} {
		host, pane, session := terminalMarkers([]byte(tc.env))
		if host != tc.host || pane != tc.pane || session != tc.session {
			t.Errorf("%q: got %q %q %q", tc.env, host, pane, session)
		}
	}
}
