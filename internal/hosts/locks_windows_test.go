package hosts

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsLockProbe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "writer.lock")
	owner, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if hasExclusiveLock(reader) {
		t.Fatal("an empty file is not proof of a live writer")
	}
	var offset windows.Overlapped
	handle := windows.Handle(owner.Fd())
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(handle, flags, 0, 1, 0, &offset); err != nil {
		t.Fatal(err)
	}
	if !hasExclusiveLock(reader) {
		t.Fatal("writer lock was missed")
	}
	if err := windows.UnlockFileEx(handle, 0, 1, 0, &offset); err != nil {
		t.Fatal(err)
	}
	if hasExclusiveLock(reader) {
		t.Fatal("session still live after writer unlocked")
	}
}
