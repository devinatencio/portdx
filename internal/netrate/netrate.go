// Package netrate reads machine-wide interface byte counters so callers can
// derive a transfer rate between samples. Counters exclude loopback.
package netrate

// Counters is a cumulative byte count for all non-loopback interfaces.
type Counters struct {
	RXBytes uint64
	TXBytes uint64
}
