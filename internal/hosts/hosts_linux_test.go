package hosts

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"agentui/internal/usage"
)

func fakeAgent(t *testing.T, proc, pid, comm, cmd, env string) {
	t.Helper()
	dir := filepath.Join(proc, pid)
	hostFixture(t, dir+"/comm", comm+"\n")
	hostFixture(t, dir+"/stat", pid+" (name with ) spaces) S 1 1 1 42 "+strings.Repeat("0 ", 14)+"1234")
	hostFixture(t, dir+"/cmdline", cmd+"\x00")
	hostFixture(t, dir+"/environ", env+"\x00")
	if err := os.Symlink("/work", dir+"/cwd"); err != nil {
		t.Fatal(err)
	}
}

func TestHerdrSavedVsLive(t *testing.T) {
	root := t.TempDir()
	path := root + "/session.json"
	hostFixture(t, path, `{"workspaces":[{"id":"w3","public_pane_numbers":{"1":4,"5":2},"tabs":[{"panes":{
		"1":{"agent_session":{"agent":"agy","kind":"id","value":"1"},"agent_name":"worker","cwd":"/work"},
		"5":{"agent_session":{"agent":"codex","kind":"id","value":"2"},"cwd":"/old"},
		"9":{"agent_session":{"agent":"other","kind":"id","value":"3"}}
	}}]}]}`)
	proc := root + "/proc"
	fakeAgent(t, proc, "31", usage.Codex, "codex", "HERDR_ENV=1\x00HERDR_PANE_ID=w3:p2")
	fakeAgent(t, proc, "32", usage.Codex, "codex\x00app-server", "HERDR_PANE_ID=w3:p2")
	fakeAgent(t, proc, "33", usage.Codex, "codex-linux-sandbox", "HERDR_PANE_ID=w3:p2")
	rows := discoverHosts([]usage.Session{{Provider: usage.Codex, ID: "2", Dir: "/right"}}, path, "", "", "", proc)
	if len(rows) != 2 || !rows[0].Saved || !rows[0].Live || rows[0].PID != 31 || rows[0].Dir != "/right" || rows[0].Host != "Herdr" || rows[0].Pane != "w3:p2" {
		t.Fatalf("bad live match: %+v", rows)
	}
	if s := rows[1]; !s.Saved || s.Live || s.Host != "Herdr" || s.Pane != "w3:p4" || s.Dir != "/work" || s.Name != "worker" {
		t.Fatalf("bad saved match: %+v", s)
	}
}

func TestHostLocks(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"thread-writer-locks/c.lock", "presence/a.lock"} {
		hostFixture(t, root+"/"+path, "")
		f, err := os.OpenFile(root+"/"+path, os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
	}
	hostFixture(t, root+"/presence/stale.lock", "")
	fakeAgent(t, root+"/proc", "21", usage.Codex, "codex", "REX_BLOCK=block:abc-1234abcd")
	rows := discoverHosts([]usage.Session{{Provider: usage.Codex, ID: "c", Dir: "/work"}}, "", "", root, root, root+"/proc")
	if len(rows) != 2 || !rows[0].Live || rows[0].PID != 21 || rows[0].Host != "Rex" || rows[0].Pane != "1234abcd" || !rows[1].Live || rows[1].ID != "a" {
		t.Fatalf("bad lock match: %+v", rows)
	}
}

func TestClaudeRegistry(t *testing.T) {
	root := t.TempDir()
	proc := root + "/proc"
	if err := os.MkdirAll(proc+"/self/ns", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pid:[1]", proc+"/self/ns/pid"); err != nil {
		t.Fatal(err)
	}
	hostFixture(t, root+"/sessions/21.json", `{"pid":21,"sessionId":"a","kind":"interactive","status":"idle","procStart":"1234","pidDomain":"linux:abc:pid:[1]"}`)
	hostFixture(t, root+"/sessions/22.json", `{"pid":22,"sessionId":"b","kind":"interactive","procStart":"1000"}`)
	hostFixture(t, root+"/sessions/23.json", `{"pid":23,"sessionId":"c","kind":"interactive","pidDomain":"linux:abc:pid:[2]"}`)
	fakeAgent(t, proc, "21", "claude", "claude", "REX_SESSION=session:1111-2222")
	fakeAgent(t, proc, "22", "unrelated", "unrelated", "REX_BLOCK=b")
	rows := discoverHosts(nil, "", root, "", "", proc)
	if len(rows) != 2 || !rows[0].Live || rows[0].ID != "a" || rows[0].Host != "Rex" || rows[0].Status != "idle" || rows[1].Live || !rows[1].Saved || rows[1].ID != "c" {
		t.Fatalf("bad registry match: %+v", rows)
	}
}

func TestHostProcessWithoutLogs(t *testing.T) {
	proc := t.TempDir()
	fakeAgent(t, proc, "13", usage.Agy, "agy", "REX_SERVER=not-a-terminal")
	fakeAgent(t, proc, "14", usage.Codex, "codex\x00resume\x00big", "REX_BLOCK=b\x00HERDR_ENV=1")
	rows := discoverHosts([]usage.Session{{Provider: usage.Codex, ID: "big"}}, "", "", "", "", proc)
	if len(rows) != 2 || rows[0].Host != "Herdr+Rex" || rows[0].PID != 14 || rows[1].Host != "" || rows[1].ID != "pid-13" || !rows[1].Live {
		t.Fatalf("bad process match: %+v", rows)
	}
}

func TestHostConcurrentTerminals(t *testing.T) {
	proc := t.TempDir()
	fakeAgent(t, proc, "11", usage.Agy, "agy", "REX_BLOCK=block:abc-1234abcd")
	fakeAgent(t, proc, "12", usage.Agy, "agy", "HERDR_ENV=1")
	if err := os.Mkdir(proc+"/11/fd", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/app/presence/right.lock", proc+"/11/fd/8"); err != nil {
		t.Fatal(err)
	}
	rows := discoverHosts([]usage.Session{
		{Provider: usage.Agy, ID: "left", Dir: "/work", Live: true},
		{Provider: usage.Agy, ID: "right", Dir: "/work", Live: true},
	}, "", "", "", "", proc)
	if len(rows) != 2 || rows[1].Host != "Rex" || rows[0].Host != "Herdr" {
		t.Fatalf("bad fd match: %+v", rows)
	}
}

func TestOpenCodeTabsAndTerminals(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	hostFixture(t, root+"/opencode/latest/tui/tabs.json", `{"global":{"tabs":[{"sessionID":"missing"},{"sessionID":"sub"}]},"cwd":{"/work":{"tabs":[{"sessionID":"tab","title":"ignored"}]}}}`)
	sessions := []usage.Session{
		{Provider: usage.OpenCode, ID: "tab", Dir: "/work"},
		{Provider: usage.OpenCode, ID: "sub", Dir: "/work", Parent: "tab"},
		{Provider: usage.OpenCode, ID: "other", Dir: "/work"},
		{Provider: usage.Codex, ID: "tab", Dir: "/work"},
	}
	markOpenCodeTabs(sessions)
	if !sessions[0].Saved || sessions[0].Live || sessions[0].Name != "" || sessions[1].Saved || sessions[2].Saved || sessions[3].Saved {
		t.Fatal("wrong saved tabs", sessions)
	}
	proc := root + "/proc"
	fakeAgent(t, proc, "11", usage.OpenCode, "opencode\x00--auto", "REX_BLOCK=block:abc-1234abcd")
	fakeAgent(t, proc, "12", "opencode-cli", "opencode-cli\x00--standalone", "HERDR_ENV=1\x00HERDR_PANE_ID=w2:p3")
	herdr := root + "/session.json"
	hostFixture(t, herdr, `{"workspaces":[{"id":"w2","public_pane_numbers":{"foo":3},"tabs":[{"panes":{"foo":{"agent_name":"worker","agent_session":{"agent":"opencode","kind":"id","value":"other"}}}}]}]}`)
	rows := discoverHosts(sessions, herdr, "", "", "", proc)
	if len(rows) != 4 || rows[0].Host != "Rex" || rows[0].PID != 11 || !rows[0].Live || rows[2].Host != "Herdr" || rows[2].PID != 12 || rows[2].Name != "worker" || !rows[2].Live {
		t.Fatalf("bad OpenCode tabs %+v", rows)
	}
}

func TestOpenCodeCLI(t *testing.T) {
	for _, flags := range []string{"--session\x00b", "-s\x00b", "--session=b", "-s=b", "mini\x00-s\x00b", "--prompt\x00run\x00-s\x00b"} {
		proc := t.TempDir()
		fakeAgent(t, proc, "11", "opencode-linux-", "opencode\x00"+flags, "REX_BLOCK=block:abc-1234abcd")
		rows := discoverHosts([]usage.Session{
			{Provider: usage.OpenCode, ID: "a", Dir: "/work", Saved: true},
			{Provider: usage.OpenCode, ID: "b", Dir: "/work"},
		}, "", "", "", "", proc)
		if len(rows) != 2 || rows[0].Live || !rows[1].Live || rows[1].Host != "Rex" {
			t.Fatalf("%q: %+v", flags, rows)
		}
	}
	proc := t.TempDir()
	fakeAgent(t, proc, "11", usage.OpenCode, "opencode\x00--prompt\x00-s\x00--\x00--session=b", "REX_BLOCK=b")
	rows := discoverHosts([]usage.Session{
		{Provider: usage.OpenCode, ID: "a", Dir: "/work", Saved: true},
		{Provider: usage.OpenCode, ID: "b", Dir: "/work", Saved: true},
	}, "", "", "", "", proc)
	if len(rows) != 2 || rows[0].Live || rows[1].Live {
		t.Fatalf("wrong ambiguous match: %+v", rows)
	}
}

func TestOpenCodeHeadless(t *testing.T) {
	proc := t.TempDir()
	fakeAgent(t, proc, "11", usage.OpenCode, "opencode\x00serve", "HERDR_ENV=1")
	fakeAgent(t, proc, "12", usage.OpenCode, "opencode\x00--log-level\x00debug\x00service\x00start", "HERDR_ENV=1")
	fakeAgent(t, proc, "13", usage.OpenCode, "opencode\x00run\x00--session\x00b", "REX_BLOCK=b")
	fakeAgent(t, proc, "14", usage.OpenCode, "opencode\x00session\x00list", "REX_BLOCK=b")
	rows := discoverHosts(nil, "", "", "", "", proc)
	if len(rows) != 0 {
		t.Fatal("included headless helpers", rows)
	}
}

func TestRexNamedHerdrPanes(t *testing.T) {
	root := t.TempDir()
	path := root + "/session.json"
	hostFixture(t, path, `{"workspaces":[{"id":"w2","public_pane_numbers":{"1":1},"tabs":[{"panes":{
		"1":{"agent_session":{"agent":"codex","kind":"id","value":"default-id"}}
	}}]}]}`)
	hostFixture(t, root+"/sessions/one/session.json", `{"workspaces":[{"id":"w2","public_pane_numbers":{"1":1},"tabs":[{"panes":{
		"1":{"agent_session":{"agent":"codex","kind":"id","value":"named-id"}}
	}}]}]}`)
	hostFixture(t, root+"/sessions/two/session.json", `{"workspaces":[{"id":"w2","public_pane_numbers":{"1":1},"tabs":[{"panes":{
		"1":{"managed_agent_kind":"codex","agent_name":"designer"}
	}}]}]}`)
	proc := root + "/proc"
	env := "REX_BLOCK=block:abc-1234abcd\x00HERDR_PANE_ID=w2:p1\x00HERDR_SESSION="
	fakeAgent(t, proc, "31", usage.Codex, "codex", env+"one")
	fakeAgent(t, proc, "32", usage.Codex, "codex\x00resume\x00target", env+"two")
	fakeAgent(t, proc, "33", usage.Codex, "codex", env+"three")
	fakeAgent(t, proc, "34", usage.Codex, "codex", "REX_BLOCK=block:abc-1234abcd")
	rows := discoverHosts([]usage.Session{{Provider: usage.Codex, ID: "target"}}, path, "", "", "", proc)
	byID := make(map[string]usage.Session)
	for _, r := range rows {
		byID[r.ID] = r
	}
	if r := byID["default-id"]; len(rows) != 5 || r.Live || r.HerdrSession != "default" {
		t.Fatal(rows)
	}
	for i, want := range []struct{ id, session string }{{"named-id", "one"}, {"target", "two"}, {"pid-33", "three"}} {
		r := byID[want.id]
		if !r.Live || r.PID != 31+i || r.HerdrSession != want.session || r.Host != "Herdr+Rex" || r.Pane != "w2:p1" {
			t.Fatal(r)
		}
	}
	if r := byID["target"]; r.Name != "designer" || !r.Saved {
		t.Fatal(r)
	}
	if r := byID["pid-34"]; !r.Live || r.Host != "Rex" || r.Pane != "1234abcd" || r.HerdrSession != "" {
		t.Fatal(r)
	}
}
