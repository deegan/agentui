package main

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// A checkpoint can update the database without updating the WAL or vice
// versa. Check both, and return a copy so host detection never enters the cache.
type openCodeReader struct {
	path     string
	db, wal  os.FileInfo
	sessions []Session
}

func sameOpenCodeFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (o *openCodeReader) readOpenCode(root string) ([]Session, error) {
	if root == "" {
		return nil, nil
	}
	path, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	db, err := os.Stat(path)
	if err == nil && db.IsDir() {
		dir := path
		for _, name := range []string{"opencode.db", "opencode-v2.db"} {
			path = filepath.Join(dir, name)
			db, err = os.Stat(path)
			if !os.IsNotExist(err) {
				break
			}
		}
		if os.IsNotExist(err) {
			*o = openCodeReader{}
			return readOpenCodeJSON(filepath.Join(dir, "storage"))
		}
	}
	if os.IsNotExist(err) {
		*o = openCodeReader{}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	wal, err := os.Stat(path + "-wal")
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if o.path != path {
		*o = openCodeReader{path: path}
	}
	if !sameOpenCodeFile(db, o.db) || !sameOpenCodeFile(wal, o.wal) {
		sessions, err := readOpenCodeDB(path, wal != nil && wal.Size() > 0)
		if err != nil {
			return slices.Clone(o.sessions), err
		}
		o.db, o.wal, o.sessions = db, wal, sessions
	}
	return slices.Clone(o.sessions), nil
}

type ocSession struct {
	Session
	start, modelAt, usageAt int64
	fork                    bool
	counters, spent         Tokens
}

type ocData struct {
	sessions map[string]*ocSession
	seen     map[string]bool
}

func newOCData() ocData {
	return ocData{make(map[string]*ocSession), make(map[string]bool)}
}

func (d ocData) session(id string) *ocSession {
	s := d.sessions[id]
	if s == nil {
		s = &ocSession{Session: Session{Provider: opencode, ID: id}}
		d.sessions[id] = s
	}
	return s
}

func (d ocData) result() []Session {
	out := make([]Session, 0, len(d.sessions))
	for _, s := range d.sessions {
		// Session counters include background work that has no message.
		// Use only the residual, and never reintroduce a fork's copied history.
		if !s.fork && s.counters.Total() > s.spent.Total() {
			t := Tokens{
				Input: s.counters.Input - s.spent.Input, Output: s.counters.Output - s.spent.Output,
				Read: s.counters.Read - s.spent.Read, Write: s.counters.Write - s.spent.Write,
			}
			// A partial or differently classified counter must not inflate a total.
			if t.Input >= 0 && t.Output >= 0 && t.Read >= 0 && t.Write >= 0 {
				s.Events = append(s.Events, Event{At: s.Last, Tokens: t, EstimatedTime: true})
			}
		}
		out = append(out, s.Session)
	}
	slices.SortFunc(out, func(a, b Session) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func readOpenCodeDB(path string, hasWAL bool) ([]Session, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	if !hasWAL {
		u.RawQuery += "&immutable=1"
	} else if _, err := os.Stat(path + "-shm"); err != nil {
		// Do not create a shared-memory file in the user's data directory.
		return nil, err
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	// Get session counters and individual messages from the same snapshot.
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	d := newOCData()
	// Migrated installations may have both V2 and V1. Prefer V2 metadata
	// and deduplicate by message ID across both stores.
	for _, table := range []string{"session_v2", "session"} {
		if err := d.readSessions(tx, table); err != nil {
			return nil, err
		}
	}
	for _, table := range []string{"session_message", "message"} {
		if err := d.readMessages(tx, table); err != nil {
			return nil, err
		}
	}
	return d.result(), nil
}

// Table and column names are constants in the two calls below. Older
// versions lack model, status and aggregate counter columns.
func ocRows(tx *sql.Tx, table string, cols ...string) (*sql.Rows, error) {
	metadata, err := tx.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer metadata.Close()
	present := map[string]bool{}
	for metadata.Next() {
		var name string
		if err := metadata.Scan(&name); err != nil {
			return nil, err
		}
		present[name] = true
	}
	if err := metadata.Err(); err != nil || len(present) == 0 {
		return nil, err
	}
	for i, col := range cols {
		fallback := "''"
		if strings.HasPrefix(col, "time_") || strings.HasPrefix(col, "tokens_") {
			fallback = "0"
		}
		if present[col] {
			cols[i] = "coalesce(" + col + "," + fallback + ")"
		} else {
			cols[i] = fallback
		}
	}
	where := ""
	if table == "session_message" && present["type"] {
		where = " WHERE type IN ('assistant','compaction')"
	}
	return tx.Query("SELECT " + strings.Join(cols, ",") + " FROM " + table + where)
}

func (d ocData) readSessions(tx *sql.Tx, table string) error {
	rows, err := ocRows(tx, table, "id", "parent_id", "directory", "model", "time_created", "time_updated",
		"time_busy", "time_idle", "fork_session_id", "tokens_input", "tokens_output", "tokens_reasoning", "tokens_cache_read", "tokens_cache_write")
	if err != nil || rows == nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var s ocSession
		var model, fork string
		var updated, busy, idle, reasoning int64
		t := &s.counters
		if err := rows.Scan(&s.ID, &s.Parent, &s.Dir, &model, &s.start, &updated, &busy, &idle, &fork,
			&t.Input, &t.Output, &reasoning, &t.Read, &t.Write); err != nil {
			return err
		}
		if s.ID == "" || d.sessions[s.ID] != nil {
			continue
		}
		s.Provider = opencode
		s.fork = fork != ""
		t.Output += reasoning
		s.Model = ocModel("", "", json.RawMessage(model))
		if at := max(s.start, updated, busy, idle); at > 0 {
			s.Last = time.UnixMilli(at)
		}
		switch {
		case busy > idle:
			s.Status = "working"
		case idle > 0:
			s.Status = "idle"
		}
		d.sessions[s.ID] = &s
	}
	return rows.Err()
}

func ocModel(provider, id string, nested json.RawMessage) string {
	var m struct{ ProviderID, ID, ModelID string }
	if len(nested) > 0 && json.Unmarshal(nested, &m) != nil && id == "" {
		_ = json.Unmarshal(nested, &id)
	}
	id = cmp.Or(id, m.ID, m.ModelID)
	provider = cmp.Or(provider, m.ProviderID)
	if provider != "" && id != "" && !strings.HasPrefix(id, provider+"/") {
		return provider + "/" + id
	}
	return id
}

func (d ocData) readMessages(tx *sql.Tx, table string) error {
	rows, err := ocRows(tx, table, "id", "session_id", "type", "time_created", "data")
	if err != nil || rows == nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, session, role string
		var created int64
		var raw sql.RawBytes
		if err := rows.Scan(&id, &session, &role, &created, &raw); err != nil {
			return err
		}
		d.message(raw, id, session, role, created)
	}
	return rows.Err()
}

func (d ocData) message(raw []byte, id, session, role string, created int64) {
	var msg struct {
		ID, SessionID, Role, ProviderID, ModelID string
		Model                                    json.RawMessage
		Time                                     struct{ Created, Completed int64 }
		Path                                     struct{ Cwd string }
		Tokens                                   struct {
			Input, Output, Reasoning int64
			Cache                    struct{ Read, Write int64 }
		}
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	session = cmp.Or(session, msg.SessionID)
	id = cmp.Or(id, msg.ID)
	role = cmp.Or(role, msg.Role)
	if session == "" || d.seen[id] || (role != "assistant" && role != "compaction" && role != "user") {
		return
	}
	s := d.session(session)
	at := cmp.Or(msg.Time.Created, created)
	// V1 copies a fork's old messages with new IDs but original times.
	if at > 0 && at < s.start && (s.fork || msg.Role != "") {
		s.fork = true
		return
	}
	if id != "" {
		d.seen[id] = true
	}
	if s.Dir == "" {
		s.Dir = msg.Path.Cwd
	}
	if last := max(at, msg.Time.Completed); last > 0 && time.UnixMilli(last).After(s.Last) {
		s.Last = time.UnixMilli(last)
	}
	if role != "compaction" && at >= s.modelAt {
		if name := ocModel(msg.ProviderID, msg.ModelID, msg.Model); name != "" {
			s.Model, s.modelAt = name, at
		}
	}
	if role == "user" {
		return
	}
	u := msg.Tokens
	t := Tokens{Input: u.Input, Output: u.Output + u.Reasoning, Read: u.Cache.Read, Write: u.Cache.Write}
	if t.Total() <= 0 || t.Input < 0 || t.Output < 0 || t.Read < 0 || t.Write < 0 {
		return
	}
	if at >= s.usageAt {
		s.ContextUsed, s.usageAt = t.Total(), at
	}
	e := Event{Tokens: t, At: s.Last, EstimatedTime: at == 0}
	if at > 0 {
		e.At = time.UnixMilli(at)
	}
	s.Events = append(s.Events, e)
	s.spent.Add(t)
}

// Before SQLite, OpenCode stored JSON under storage/session/<project> and
// storage/message/<session>. Only use that tree if no database has replaced it.
func readOpenCodeJSON(root string) ([]Session, error) {
	d := newOCData()
	for _, kind := range []string{"session", "message"} {
		files, err := filepath.Glob(filepath.Join(root, kind, "*", "*.json"))
		if err != nil {
			return nil, err
		}
		for _, path := range files {
			raw, err := os.ReadFile(path)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return nil, err
			}
			if kind == "message" {
				d.message(raw, "", filepath.Base(filepath.Dir(path)), "", 0)
				continue
			}
			var row struct {
				ID, ParentID, Directory string
				Time                    struct{ Created, Updated int64 }
			}
			if json.Unmarshal(raw, &row) != nil || row.ID == "" {
				continue
			}
			s := d.session(row.ID)
			s.Parent, s.Dir, s.start = row.ParentID, row.Directory, row.Time.Created
			if at := max(row.Time.Created, row.Time.Updated); at > 0 {
				s.Last = time.UnixMilli(at)
			}
		}
	}
	return d.result(), nil
}
