// Package nettop reads per-process network byte counters on macOS.
package nettop

import "context"

// Process is one process summary from nettop.
type Process struct {
	Name    string
	PID     int
	RXBytes uint64
	TXBytes uint64
}

// Supported reports whether per-process counters are available.
func Supported() bool {
	return supported
}

// Read returns current per-process cumulative counters.
func Read(ctx context.Context) ([]Process, error) {
	return read(ctx)
}
