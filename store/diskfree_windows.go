//go:build windows

package store

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// FreeDiskMB returns the free space, in MiB, of the volume holding path.
func FreeDiskMB(path string) (int64, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return 0, err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return int64(free >> 20), nil
}
