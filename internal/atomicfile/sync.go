package atomicfile

import (
	"os"
	"runtime"
)

// Sync flushes a file or directory after publication. Windows does not
// support FlushFileBuffers on a directory handle. File contents are still
// flushed there, without a guarantee of directory entry durability.
func Sync(f *os.File) error {
	if runtime.GOOS == "windows" {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
	}
	return f.Sync()
}

// OpenForSync opens an existing file for verification and a subsequent flush.
// Windows requires write access for FlushFileBuffers.
func OpenForSync(root *os.Root, name string) (*os.File, error) {
	if runtime.GOOS == "windows" {
		return root.OpenFile(name, os.O_RDWR, 0)
	}
	return root.Open(name)
}
