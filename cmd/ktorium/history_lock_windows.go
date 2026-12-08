package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockScriptHistoryFile(file *os.File) (func(), error) {
	handle := windows.Handle(file.Fd())
	var region windows.Overlapped
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &region); err != nil {
		return nil, err
	}
	return func() {
		windows.UnlockFileEx(handle, 0, 1, 0, &region)
		file.Close()
	}, nil
}

func tryLockRecoveryFile(file *os.File) (bool, error) {
	var region windows.Overlapped
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &region)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}
