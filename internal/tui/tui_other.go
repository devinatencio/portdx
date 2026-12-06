//go:build !linux && !darwin

package tui

import (
	"context"
	"fmt"
)

// Run is a stub for platforms without a terminal backend yet.
func Run(context.Context, Options) error {
	return fmt.Errorf("the interactive TUI is not supported on this OS yet")
}
