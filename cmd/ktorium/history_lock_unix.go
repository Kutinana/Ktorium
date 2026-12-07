//go:build darwin || linux || dragonfly || freebsd || netbsd || openbsd || solaris

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockScriptHistoryFile(file *os.File) (func(), error) {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return nil, err
		}
		// Closing the descriptor releases the advisory lock.
		return func() { file.Close() }, nil
	}
}
