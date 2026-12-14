package sqlitevault

import (
	"fmt"
	"os"
	"syscall"
)

func lockFile(path string, exclusive bool) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("prepare vault lock: %w", err)
	}

	share := uint32(syscall.FILE_SHARE_READ)
	if exclusive {
		share = 0
	}

	handle, err := syscall.CreateFile(
		name,
		syscall.GENERIC_READ,
		share,
		nil,
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("acquire vault lock: %w", err)
	}

	return os.NewFile(uintptr(handle), path), nil
}
