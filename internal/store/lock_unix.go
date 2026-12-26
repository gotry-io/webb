//go:build unix

package store

import (
	"errors"
	"os"
	"syscall"
)

// lock takes a file for this process alone, until it is closed.
func lock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another webb is using it")
		}
		return nil, err
	}
	return file, nil
}
