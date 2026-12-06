package tui

import (
	"context"
	"time"

	"portdx/internal/model"
)

// Options configures the interactive view.
type Options struct {
	Title         string
	Refresh       time.Duration // 0 disables auto-refresh
	Color         bool
	KillTimeout   time.Duration
	Connections   bool // start in the connections view
	RDNS          bool // start with reverse-DNS names enabled
	ListenerMatch func(uint16) bool
	Fetch         func(context.Context) ([]model.Binding, error)
}
