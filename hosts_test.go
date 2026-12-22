package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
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
	fakeAgent(t, proc, "31", codex, "codex", "HERDR_ENV=1\x00HERDR_PANE_ID=w3:p2")
	fakeAgent(t, proc, "32", codex, "codex\x00app-server", "HERDR_PANE_ID=w3:p2")
	fakeAgent(t, proc, "33", codex, "codex-linux-sandbox", "HERDR_PANE_ID=w3:p2")
	rows := discoverHosts([]Session{{Provider: codex, ID: "2", Dir: "/right"}}, path, "", "", "", proc)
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
	fakeAgent(t, root+"/proc", "21", codex, "codex", "REX_BLOCK=block:abc-1234abcd")
	rows := discoverHosts([]Session{{Provider: codex, ID: "c", Dir: "/work"}}, "", "", root, root, root+"/proc")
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
	fakeAgent(t, proc, "13", agy, "agy", "REX_SERVER=not-a-terminal")
	fakeAgent(t, proc, "14", codex, "codex\x00resume\x00big", "REX_BLOCK=b\x00HERDR_ENV=1")
	rows := discoverHosts([]Session{{Provider: codex, ID: "big"}}, "", "", "", "", proc)
	if len(rows) != 2 || rows[0].Host != "Herdr+Rex" || rows[0].PID != 14 || rows[1].Host != "" || rows[1].ID != "pid-13" || !rows[1].Live {
		t.Fatalf("bad process match: %+v", rows)
	}
}

func TestHostConcurrentTerminals(t *testing.T) {
	proc := t.TempDir()
	fakeAgent(t, proc, "11", agy, "agy", "REX_BLOCK=block:abc-1234abcd")
	fakeAgent(t, proc, "12", agy, "agy", "HERDR_ENV=1")
	if err := os.Mkdir(proc+"/11/fd", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/app/presence/right.lock", proc+"/11/fd/8"); err != nil {
		t.Fatal(err)
	}
	rows := discoverHosts([]Session{
		{Provider: agy, ID: "left", Dir: "/work", Live: true},
		{Provider: agy, ID: "right", Dir: "/work", Live: true},
	}, "", "", "", "", proc)
	if len(rows) != 2 || rows[1].Host != "Rex" || rows[0].Host != "Herdr" {
		t.Fatalf("bad fd match: %+v", rows)
	}
}
