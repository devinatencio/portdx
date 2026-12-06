// Package resolve dispatches to the backend for the current operating system.
package resolve

import (
	"context"
	"fmt"
	"runtime"

	"portdx/internal/darwin"
	"portdx/internal/group"
	"portdx/internal/hint"
	"portdx/internal/linux"
	"portdx/internal/model"
	"portdx/internal/service"
)

// Bindings returns every socket the backend can see, with owners attached and
// grouped into logical listeners.
func Bindings(ctx context.Context, opt model.Options) ([]model.Binding, error) {
	var (
		out []model.Binding
		err error
	)
	switch runtime.GOOS {
	case "linux":
		out, err = linux.Bindings(ctx, opt)
	case "darwin":
		out, err = darwin.Bindings(ctx, opt)
	default:
		return nil, fmt.Errorf("unsupported operating system %q", runtime.GOOS)
	}
	if err != nil {
		return nil, err
	}
	return service.Apply(hint.Apply(group.Bindings(out))), nil
}

// ReadProcess resolves a single PID using the platform backend.
func ReadProcess(pid int) (model.Process, error) {
	switch runtime.GOOS {
	case "linux":
		return linux.ReadProcess(pid)
	case "darwin":
		return darwin.ReadProcess(pid)
	default:
		return model.Process{}, fmt.Errorf("unsupported operating system %q", runtime.GOOS)
	}
}

// Name reports the default backend for the current OS, for --debug.
func Name() string {
	switch runtime.GOOS {
	case "linux":
		return "netlink"
	case "darwin":
		return "lsof"
	default:
		return "unknown"
	}
}
