package hosts

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// A shared lock on the first byte conflicts with a whole-file writer lock
// even when the lock file is empty. Never wait for the owner.
func hasExclusiveLock(f *os.File) bool {
	handle := windows.Handle(f.Fd())
	var offset windows.Overlapped
	err := windows.LockFileEx(handle, windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &offset)
	if err == nil {
		windows.UnlockFileEx(handle, 0, 1, 0, &offset)
	}
	return errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
