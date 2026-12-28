//go:build !windows

package stage

import "os"

func openMedia(path string) (*os.File, error) {
	return os.Open(path)
}
