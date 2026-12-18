package store

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"time"
)

// RenameRetrying renames from over to. On Windows a file open elsewhere,
// being read, cannot be replaced until it is let go, so for half a second
// it tries again, waiting longer each time (#320).
func RenameRetrying(from, to string) error {
	err := os.Rename(from, to)
	for wait := time.Millisecond; err != nil && renameBusy(err) && wait < 512*time.Millisecond; wait *= 2 {
		time.Sleep(wait)
		err = os.Rename(from, to)
	}
	return err
}

// renameBusy is whether a rename failed only for another handle on the file:
// access denied or a sharing violation, on Windows.
func renameBusy(err error) bool {
	const sharingViolation = syscall.Errno(32) // ERROR_SHARING_VIOLATION
	return runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, sharingViolation))
}
