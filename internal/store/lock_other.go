//go:build !unix

package store

import "os"

// lock opens the file. This system offers no lock through the standard library, so
// that one server uses a directory is its user's care.
func lock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}
