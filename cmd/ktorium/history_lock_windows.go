package main

import (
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
