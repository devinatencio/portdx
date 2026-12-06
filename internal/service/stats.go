// Package service attaches connection statistics to listening sockets.
package service

import "portdx/internal/model"

type key struct {
	proto model.Proto
	port  uint16
}

type counts struct {
	active    int
	closeWait int
	timeWait  int
}

// Apply fills Conns, CloseWait, and TimeWait on listener bindings by counting
// non-listening sockets that share the same protocol and local port.
func Apply(bindings []model.Binding) []model.Binding {
	byPort := make(map[key]counts)
	for _, b := range bindings {
		if b.Socket.State == model.Listen {
			continue
		}
		k := key{b.Socket.Proto, b.Socket.Local.Port}
		c := byPort[k]
		switch b.Socket.State {
		case model.Established:
			c.active++
		case model.CloseWait:
			c.closeWait++
		case model.TimeWait:
			c.timeWait++
		}
		byPort[k] = c
	}

	for i := range bindings {
		if bindings[i].Socket.State != model.Listen {
			continue
		}
		c := byPort[key{bindings[i].Socket.Proto, bindings[i].Socket.Local.Port}]
		bindings[i].Conns = c.active
		bindings[i].CloseWait = c.closeWait
		bindings[i].TimeWait = c.timeWait
	}
	return bindings
}
