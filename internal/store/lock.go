package store

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrLocked means another copy of Sumi is using the data directory.
var ErrLocked = errors.New("another copy of Sumi is running")

// Lock claims dir for this process, so that two copies of Sumi can't
// overwrite each other's data. The system drops the claim when the process
// ends, however that happens. If the file system has no support for locks,
// Lock succeeds without one.
func Lock(dir string) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil {
		return nil, err
	}
	if f == nil {
		return func() {}, nil
	}
	return func() { f.Close() }, nil
}
