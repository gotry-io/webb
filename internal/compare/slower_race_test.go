//go:build race

package compare

// The race detector makes comparing some fifty times slower.
const slower = 100
