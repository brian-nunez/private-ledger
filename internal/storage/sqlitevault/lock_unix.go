//go:build unix

package sqlitevault

import (
	"fmt"
	"os"
	"syscall"
)

func lockFile(path string, exclusive bool) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, filePerms)
	if err != nil {
		return nil, fmt.Errorf("prepare vault lock: %w", err)
	}

	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}

	if err = syscall.Flock(int(file.Fd()), mode|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("acquire vault lock: %w", err)
	}

	return file, nil
}
