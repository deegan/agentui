package sources

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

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
