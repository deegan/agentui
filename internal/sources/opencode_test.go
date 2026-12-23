package sources

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"agentui/internal/usage"
)

func TestOpenCodeV2WAL(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`PRAGMA journal_mode=WAL;
		CREATE TABLE session_v2(id, parent_id, directory, model, time_created, time_updated,
		time_busy, time_idle, fork_session_id, tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write);
		CREATE TABLE session_message(id,session_id,type,time_created,data);
		INSERT INTO session_v2 VALUES
		('a',NULL,'/project','{"providerID":"local","id":"a"}',1000,1200,1100,1200,NULL,10,5,4,50,5),
		('b','a','/project','{"providerID":"local","id":"worker"}',1100,1200,1100,NULL,NULL,0,0,0,0,0),
		('c',NULL,'/project',NULL,2000,2100,NULL,NULL,'a',1,5,4,50,5);
		INSERT INTO session_message VALUES
		('m','a','assistant',1050,'{"model":{"providerID":"test","id":"beta"},"tokens":{"input":1,"output":5,"reasoning":4,"cache":{"read":50,"write":5}}}'),
		('n','a','user',1070,'{"tokens":{"input":99}}'),
		('f','c','assistant',2010,'{"time":{"created":1050},"tokens":{"input":1}}'),
		('bad','a','assistant',1100,'bad json');`)
	var o openCodeReader
	read := func() []usage.Session {
		t.Helper()
		got, err := o.readOpenCode(root)
		if err != nil || len(got) != 3 {
			t.Fatalf("got %+v, %v", got, err)
		}
		return got
	}
	got := read()
	s := got[0]
	if s.Provider != usage.OpenCode || s.Dir != "/project" || s.Model != "test/beta" || s.Status != "idle" || len(s.Events) != 2 ||
		s.Events[0].Tokens != (usage.Tokens{Input: 1, Output: 9, Read: 50, Write: 5}) || s.Events[0].At.UnixMilli() != 1050 ||
		s.ContextUsed != 65 || s.Events[1].Total() != 9 || !s.Events[1].EstimatedTime || s.Events[1].At.UnixMilli() != 1200 {
		t.Fatal(s)
	}
	if s := got[1]; s.Parent != "a" || s.Status != "working" || s.Model != "local/worker" || len(s.Events) != 0 {
		t.Fatal(s)
	}
	if len(got[2].Events) != 0 {
		t.Fatal("counted inherited fork messages")
	}
	got[0].Host = "Rex"
	if read()[0].Host != "" {
		t.Fatal("cached session was mutated")
	}
	exec(`INSERT INTO session_message VALUES ('m2','b','compaction',1500,'{"tokens":{"input":13}}');`)
	if s := read()[1]; len(s.Events) != 1 || s.Events[0].Total() != 13 || s.Last.UnixMilli() != 1500 {
		t.Fatal(s)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if s := read()[0]; len(s.Events) != 2 {
		t.Fatal(s)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 1 {
		t.Fatal("sidecar files created", files, err)
	}
}

func TestOpenCodeMixedStores(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode-v2.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE session(id,parent_id,directory,time_created);
	CREATE TABLE message(id,session_id,data);
	CREATE TABLE session_message(id,session_id,type,data);
	INSERT INTO session VALUES ('a',NULL,'/work',100);
	INSERT INTO session_message VALUES ('one','a','assistant','{"time":{"created":150},"tokens":{"input":1}}');
	INSERT INTO message VALUES
	('one','a','{"role":"assistant","time":{"created":150},"tokens":{"input":1}}'),
	('two','a','{"role":"assistant","time":{"created":200},"providerID":"thirdparty","modelID":"a","tokens":{"input":9,"output":1}}'),
	('old','a','{"role":"assistant","time":{"created":10},"tokens":{"input":99}}');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var o openCodeReader
	for _, p := range []string{root, path} {
		got, err := o.readOpenCode(p)
		if err != nil || len(got) != 1 {
			t.Fatal(got, err)
		}
		if s := got[0]; s.Model != "thirdparty/a" || len(s.Events) != 2 || s.Events[0].Total()+s.Events[1].Total() != 11 || s.Last.UnixMilli() != 200 {
			t.Fatal(s)
		}
	}
}

func TestOpenCodeJSON(t *testing.T) {
	root := t.TempDir()
	var o openCodeReader
	if got, err := o.readOpenCode(root); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	for path, raw := range map[string]string{
		"session/p/s.json": `{"id":"s","directory":"/work","time":{"created":1000,"updated":4000}}`,
		"message/s/m.json": `{"id":"m","role":"assistant","providerID":"local","modelID":"demo","time":{"created":2000},"tokens":{"input":3,"reasoning":10}}`,
	} {
		file := filepath.Join(root, "storage", path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := o.readOpenCode(root)
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if s := got[0]; s.ID != "s" || s.Dir != "/work" || s.Model != "local/demo" || len(s.Events) != 1 || s.Events[0].Total() != 13 || s.Last.UnixMilli() != 4000 {
		t.Fatal(s)
	}
}

func TestOpenCodeReplacedDatabase(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE session(id,time_created,tokens_input);
	CREATE TABLE message(id,session_id,data);
	INSERT INTO session VALUES ('a',100,999),('b',100,99);
	INSERT INTO message VALUES
	('inherited','a','{"role":"assistant","time":{"created":10},"tokens":{"input":999}}'),
	('new','a','{"role":"assistant","time":{"created":110},"tokens":{"input":8}}'),
	('partial','b','{"role":"assistant","time":{"created":110},"tokens":{"input":8,"output":2}}');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var o openCodeReader
	got, err := o.readOpenCode(root)
	if err != nil || len(got) != 2 || len(got[0].Events) != 1 || got[0].Events[0].Total() != 8 || len(got[1].Events) != 1 || got[1].Events[0].Total() != 10 {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := o.readOpenCode(root); err == nil || len(got) != 2 {
		t.Fatal("missing cached snapshot or warning", got, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, err := o.readOpenCode(root); err != nil || len(got) != 0 {
		t.Fatal("stale snapshot", got, err)
	}
}
