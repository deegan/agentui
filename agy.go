package main

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type agyStamp struct {
	mod, walMod   time.Time
	size, walSize int64
}

type agySnapshot struct {
	stamp   agyStamp
	session Session
}

type agyReader struct {
	cache map[string]agySnapshot
}

func (a *agyReader) readAgy(root string) ([]Session, error) {
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, ".gemini", "antigravity-cli")
	}
	dir, err := filepath.Abs(filepath.Join(root, "conversations"))
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		a.cache = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	next := make(map[string]agySnapshot)
	var sessions []Session
	var firstErr error
	for _, file := range files {
		if !file.Type().IsRegular() || !strings.HasSuffix(file.Name(), ".db") {
			continue
		}
		path := filepath.Join(dir, file.Name())
		info, err := file.Info()
		if err != nil {
			continue
		}
		stamp := agyStamp{mod: info.ModTime(), size: info.Size()}
		if wal, err := os.Stat(path + "-wal"); err == nil && wal.Size() > 0 {
			stamp.walMod, stamp.walSize = wal.ModTime(), wal.Size()
		}
		snapshot, cached := a.cache[path]
		if !cached || stamp != snapshot.stamp {
			s, err := readAgySession(path, stamp.walSize > 0)
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", file.Name(), err)
				}
				if !cached {
					continue
				}
			} else {
				if s.Last.IsZero() {
					s.Last = stamp.mod
				}
				snapshot = agySnapshot{stamp, s}
			}
		}
		next[path] = snapshot
		sessions = append(sessions, snapshot.session)
	}
	a.cache = next
	return sessions, firstErr
}

// Both readers pass absolute paths. Prefix Windows drive letters with a slash
// so the URI is file:///C:/... and SQLite treats the drive as part of the path.
func sqliteFileURL(path string) url.URL {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
}

func openReadOnlySQLite(path string, hasWAL bool) (*sql.DB, error) {
	uri := sqliteFileURL(path)
	// Opening a closed WAL-mode database can create -shm and -wal files.
	// Immutable mode avoids that, but ignores a live writer's WAL.
	if !hasWAL {
		uri.RawQuery += "&immutable=1"
	} else if _, err := os.Stat(path + "-shm"); err != nil {
		return nil, err
	}
	return sql.Open("sqlite", uri.String())
}

func readAgySession(path string, hasWAL bool) (Session, error) {
	db, err := openReadOnlySQLite(path, hasWAL)
	if err != nil {
		return Session{}, err
	}
	defer db.Close()
	s := Session{ID: strings.TrimSuffix(filepath.Base(path), ".db"), Provider: agy}
	var data agyProto
	if db.QueryRow("SELECT data FROM trajectory_metadata_blob WHERE id='main'").Scan(&data) == nil {
		s.Parent = string(data.bytes(5))
		workspace := data.bytes(7)
		if len(workspace) == 0 {
			workspace = data.bytes(1).bytes(1)
		}
		if u, err := url.Parse(string(workspace)); err == nil && u.Scheme == "file" {
			s.Dir = u.Path
			// A local Windows file URI carries an extra slash before the drive.
			if p := strings.TrimPrefix(u.Path, "/"); filepath.VolumeName(p) != "" {
				s.Dir = filepath.FromSlash(p)
			}
		}
	}
	if db.QueryRow("SELECT data FROM gen_metadata ORDER BY idx DESC LIMIT 1").Scan(&data) == nil {
		model := data.bytes(1)
		s.Model = string(model.bytes(21))
		if s.Model == "" {
			s.Model = string(model.bytes(19))
		}
		ctx := model.bytes(9).bytes(10)
		s.ContextUsed, s.ContextMax = ctx.number(1), ctx.number(4)
	}

	// steps.metadata and gen_metadata.data both report the same usage.
	// Count steps once, using their creation times for the activity graph.
	rows, err := db.Query("SELECT metadata FROM steps WHERE metadata IS NOT NULL ORDER BY idx")
	if err != nil {
		return Session{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if err := rows.Scan(&data); err != nil {
			return Session{}, err
		}
		ts := data.bytes(1)
		sec := ts.number(1)
		if sec == 0 {
			continue
		}
		at := time.Unix(sec, ts.number(2))
		if at.After(s.Last) {
			s.Last = at
		}
		u := data.bytes(9)
		t := Tokens{Input: u.number(2), Output: u.number(3), Write: u.number(4), Read: u.number(5)}
		if t.Total() > 0 {
			s.Events = append(s.Events, Event{At: at, Tokens: t})
		}
	}
	return s, rows.Err()
}

// agy stores protobuf blobs in SQLite. Read only the fields we need,
// skipping unrelated payloads and stopping on malformed wire data.
type agyProto []byte

func (p agyProto) bytes(field uint64) agyProto {
	b, _ := p.get(field)
	return b
}

func (p agyProto) number(field uint64) int64 {
	_, v := p.get(field)
	return v
}

func (p agyProto) get(field uint64) (agyProto, int64) {
	for len(p) > 0 {
		tag, n := binary.Uvarint(p)
		if n <= 0 || tag < 8 {
			break
		}
		p = p[n:]
		var size uint64
		switch tag & 7 {
		case 0:
			v, n := binary.Uvarint(p)
			if n <= 0 {
				return nil, 0
			}
			if tag>>3 == field {
				return nil, max(0, int64(v))
			}
			size = uint64(n)
		case 1:
			size = 8
		case 2:
			size, n = binary.Uvarint(p)
			if n <= 0 {
				return nil, 0
			}
			p = p[n:]
		case 5:
			size = 4
		default:
			return nil, 0
		}
		if size > uint64(len(p)) {
			break
		}
		if tag>>3 == field && tag&7 == 2 {
			return p[:size], 0
		}
		p = p[size:]
	}
	return nil, 0
}
