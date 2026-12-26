//go:build !unix

package document

// reserve takes memory from Go, which this system also fills as far as it is used.
func reserve(size int) ([]byte, error) { return make([]byte, size), nil }

// giveBack leaves it to Go's garbage collector.
func giveBack([]byte) {}
