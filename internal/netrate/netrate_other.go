//go:build !linux && !darwin

package netrate

import "fmt"

// Read is unavailable on this platform.
func Read() (Counters, error) {
	return Counters{}, fmt.Errorf("network counters are not supported on this OS")
}
