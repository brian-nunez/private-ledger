package sqlitevault

import (
	"errors"
	"fmt"
	"os"
)

func acquireVaultLock(path string, exclusive bool) (*os.File, error) {
	lock, err := lockFile(path+".lock", exclusive)
	if err != nil {
		return nil, fmt.Errorf("cannot lock vault %q: %w", path, errors.Join(ErrInvalidConfig, err))
	}

	return lock, nil
}

func releaseVaultLock(lock *os.File) {
	if lock != nil {
		_ = lock.Close()
	}
}
