package sources

import (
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
