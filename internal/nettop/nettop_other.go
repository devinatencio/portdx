//go:build !darwin

package nettop

import (
	"context"
	"fmt"
)

const supported = false

func read(context.Context) ([]Process, error) {
	return nil, fmt.Errorf("per-process bandwidth is only available on macOS")
}
