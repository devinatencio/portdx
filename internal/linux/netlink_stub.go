//go:build !linux

package linux

import (
	"fmt"
	"runtime"

	"portdx/internal/model"
)

// netlinkSockets is only implemented on Linux. The stub keeps the linux
// package buildable on other platforms so the /proc parsers can be unit
// tested anywhere.
func netlinkSockets(model.Options) ([]model.Socket, error) {
	return nil, fmt.Errorf("netlink backend is only available on linux (running %s)", runtime.GOOS)
}
