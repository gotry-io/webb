//go:build race

package diff

// The race detector makes comparing some fifty times slower.
const slower = 100
