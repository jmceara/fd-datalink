//go:build !windows

package store

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

// FreeDiskMB returns the free space, in MiB, of the file system holding path.
func FreeDiskMB(path string) (int64, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return 0, err
	}
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize) >> 20, nil
}
