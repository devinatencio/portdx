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
	Topology      bool // start in the process/peer topology view
	Outbound      bool // start in the outbound-only connection view
	GeoIP         bool // show the GEO column when GeoIP data is available
	RDNS          bool // start with reverse-DNS names enabled
	UDP           bool // include UDP sockets
	ListenerMatch func(uint16) bool
	// Fetch returns the current socket snapshot. The bool controls whether UDP
	// sockets are included, so the TUI can toggle UDP without restarting.
	Fetch func(context.Context, bool) ([]model.Binding, error)
}
