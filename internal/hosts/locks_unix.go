//go:build unix

package hosts

import (
	"errors"
	"os"
	"syscall"
)

// The caller closes f immediately to release any shared lock we acquired.
func hasExclusiveLock(f *os.File) bool {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	return errors.Is(err, syscall.EWOULDBLOCK)
}
