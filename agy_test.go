package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteFileURL(t *testing.T) {
	for path, want := range map[string]string{
		"/tmp/one two#.db":     "file:///tmp/one%20two%23.db?mode=ro",
		"C:/Users/A B/100%.db": "file:///C:/Users/A%20B/100%25.db?mode=ro",
	} {
		u := sqliteFileURL(filepath.FromSlash(path))
		if got := u.String(); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
	}
}

func TestAgyUsageAndWAL(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "conversations")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "first.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA journal_mode=WAL")
	exec("CREATE TABLE steps (idx INTEGER PRIMARY KEY, metadata BLOB)")
	exec("CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB)")
	exec("CREATE TABLE trajectory_metadata_blob (id TEXT, data BLOB)")

	num := func(field, value uint64) []byte {
		return binary.AppendUvarint(binary.AppendUvarint(nil, field<<3), value)
	}
	msg := func(field uint64, parts ...[]byte) []byte {
		body := bytes.Join(parts, nil)
		key := binary.AppendUvarint(nil, field<<3|2)
		return append(binary.AppendUvarint(key, uint64(len(body))), body...)
	}
	ctx := msg(9, msg(10, num(1, 5678), num(4, 512000)))
	model := msg(1, ctx, msg(19, []byte("model-id")), msg(21, []byte("Model (High)")))
	exec("INSERT INTO gen_metadata (data) VALUES (?)", model)
	workspace, wantDir := "file:///tmp/one%20two", "/tmp/one two"
	if filepath.Separator == '\\' {
		workspace, wantDir = "file:///C:/Work/one%20two", `C:\Work\one two`
	}
	exec("INSERT INTO trajectory_metadata_blob VALUES ('main', ?)", msg(7, []byte(workspace)))
	usage := msg(9, num(2, 500), num(3, 300), num(4, 20), num(5, 400), num(9, 100))
	exec("INSERT INTO steps (metadata) VALUES (?)", append(msg(1, num(1, 100)), usage...))
	exec("INSERT INTO steps (metadata) VALUES (NULL), (x'0aff')")
	var reader agyReader
	read := func() Session {
		t.Helper()
		sessions, err := reader.readAgy(root)
		if err != nil || len(sessions) != 1 {
			t.Fatalf("read returned %d sessions, err=%v", len(sessions), err)
		}
		return sessions[0]
	}
	s := read()
	if s.ID != "first" || s.Provider != agy || s.Dir != wantDir || s.Model != "Model (High)" ||
		s.ContextUsed != 5678 || s.ContextMax != 512000 || s.Last.Unix() != 100 {
		t.Fatalf("unexpected session: %+v", s)
	}
	want := Tokens{Input: 500, Output: 300, Read: 400, Write: 20}
	if len(s.Events) != 1 || s.Events[0].Tokens != want {
		t.Fatalf("unexpected events: %+v", s.Events)
	}
	exec("INSERT INTO steps (metadata) VALUES (?)", append(msg(1, num(1, 200)), usage...))
	if s = read(); len(s.Events) != 2 || s.Last.Unix() != 200 {
		t.Fatal("did not detect WAL update")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if len(read().Events) != 2 {
		t.Fatal("missing events after WAL checkpoint")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected sidecar files: %v, %v", files, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.db"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if sessions, err := reader.readAgy(root); err == nil || len(sessions) != 1 || sessions[0].ID != "first" {
		t.Fatalf("corrupt database should leave one readable session, got %d and %v", len(sessions), err)
	}
}
