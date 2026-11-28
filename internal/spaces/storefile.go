package spaces

import (
	"os"
	"path/filepath"
	"syscall"
)

// A host's spaces and layouts files can be written by more than one process: two servers of one host,
// as for two environments that reach the same state directory. So each store reads
// its file again when it changed, see stamp, and changes it under the file's lock, read afresh, so
// no process's copy in memory undoes another's change.

// fileStamp is path's stamp now, see stamp, the zero stamp for no file.
func fileStamp(path string) stamp {
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stampOf(info)
}

// lockFile holds the lock of the file at path, PATH.lock beside it, until unlock, waiting for another
// process that holds it.
func lockFile(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}
