//go:build unix

package document

import (
	"fmt"
	"syscall"
)

// reserve takes memory from the system, past Go's garbage collector.
func reserve(size int) ([]byte, error) {
	space, err := syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, fmt.Errorf("there is no memory for it: %w", err)
	}
	return space, nil
}

func giveBack(space []byte) { syscall.Munmap(space) }
