// Package group turns raw sockets into logical listeners.
//
// Two kernel-observable patterns are much noisier than they should be:
//
//   - SO_REUSEPORT: several sockets (often in different processes) listen on
//     the exact same address and port, and the kernel load-balances between
//     them. Users think of this as one service.
//   - Dual-stack wildcards: an IPv4 0.0.0.0 listener and an IPv6 :: listener on
//     the same port usually represent one service. Listing both is confusing.
//
// A binding is also "shared" when multiple PIDs hold the same socket inode
// (a forked/prefork server). That is set by the backend and preserved here.
package group

import (
	"fmt"
	"net/netip"
	"sort"

	"portdx/internal/model"
)

// Bindings groups and sorts raw bindings. Non-listen sockets are never merged:
// two established connections on the same local port are distinct connections,
// not a reusable listener.
func Bindings(in []model.Binding) []model.Binding {
	var listeners, others []model.Binding
	for _, b := range in {
		if b.GroupSize < 1 {
			b.GroupSize = 1
		}
		if b.Socket.State == model.Listen {
			listeners = append(listeners, b)
		} else {
			others = append(others, b)
		}
	}

	groups := make(map[string][]model.Binding)
	var order []string
	for _, b := range listeners {
		key := endpointKey(b.Socket)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], b)
	}

	merged := make([]model.Binding, 0, len(order))
	for _, key := range order {
		merged = append(merged, mergeEndpoint(groups[key]))
	}
	merged = mergeDualStack(merged)

	out := make([]model.Binding, 0, len(others)+len(merged))
	out = append(out, others...)
	out = append(out, merged...)
	sortBindings(out)
	return out
}

func endpointKey(s model.Socket) string {
	return fmt.Sprintf("%d|%d|%s|%d", s.Proto, s.Family, s.Local.IP, s.Local.Port)
}

func mergeEndpoint(bs []model.Binding) model.Binding {
	if len(bs) == 1 {
		return bs[0]
	}

	sort.SliceStable(bs, func(i, j int) bool {
		return firstPID(bs[i]) < firstPID(bs[j])
	})

	out := bs[0]
	out.ReusePort = true
	out.GroupSize = 0
	out.Shared = false

	anyHidden := false
	anyDenied := false
	hiddenUser := ""
	var procs []model.Process
	for _, b := range bs {
		out.GroupSize += max(1, b.GroupSize)
		out.Shared = out.Shared || b.Shared
		anyHidden = anyHidden || b.Hidden
		anyDenied = anyDenied || b.HiddenDenied
		if hiddenUser == "" {
			hiddenUser = b.HiddenUser
		}
		procs = appendUniqueProcesses(procs, b.Processes)
	}
	out.Processes = procs
	out.Hidden = len(procs) == 0 && anyHidden
	if out.Hidden {
		out.HiddenUser = hiddenUser
		out.HiddenDenied = anyDenied
	} else {
		out.HiddenUser = ""
		out.HiddenDenied = false
	}
	return out
}

func mergeDualStack(bs []model.Binding) []model.Binding {
	// Index the IPv4 wildcard listeners by protocol+port.
	v4 := make(map[string]int)
	for i, b := range bs {
		s := b.Socket
		if s.State != model.Listen || s.Family != model.V4 || s.Local.IP != netip.IPv4Unspecified() {
			continue
		}
		v4[dualKey(s.Proto, s.Local.Port)] = i
	}

	consumed := make(map[int]bool)
	for i, b := range bs {
		s := b.Socket
		if s.State != model.Listen || s.Family != model.V6 || s.Local.IP != netip.IPv6Unspecified() {
			continue
		}
		j, ok := v4[dualKey(s.Proto, s.Local.Port)]
		if !ok || consumed[j] || i == j {
			continue
		}

		other := bs[j]
		bs[i].DualStack = true
		bs[i].GroupSize = max(1, bs[i].GroupSize) + max(1, other.GroupSize)
		bs[i].ReusePort = bs[i].ReusePort || other.ReusePort
		bs[i].Shared = bs[i].Shared || other.Shared
		bs[i].Processes = appendUniqueProcesses(bs[i].Processes, other.Processes)
		bs[i].Hidden = len(bs[i].Processes) == 0 && (bs[i].Hidden || other.Hidden)
		if bs[i].Hidden {
			if bs[i].HiddenUser == "" {
				bs[i].HiddenUser = other.HiddenUser
			}
			bs[i].HiddenDenied = bs[i].HiddenDenied || other.HiddenDenied
		} else {
			bs[i].HiddenUser = ""
			bs[i].HiddenDenied = false
		}
		consumed[j] = true
	}

	out := make([]model.Binding, 0, len(bs))
	for i, b := range bs {
		if !consumed[i] {
			out = append(out, b)
		}
	}
	return out
}

func dualKey(proto model.Proto, port uint16) string {
	return fmt.Sprintf("%d|%d", proto, port)
}

func appendUniqueProcesses(dst, src []model.Process) []model.Process {
	seen := make(map[int]bool, len(dst)+len(src))
	for _, p := range dst {
		seen[p.PID] = true
	}
	for _, p := range src {
		if !seen[p.PID] {
			seen[p.PID] = true
			dst = append(dst, p)
		}
	}
	sort.SliceStable(dst, func(i, j int) bool { return dst[i].PID < dst[j].PID })
	return dst
}

func firstPID(b model.Binding) int {
	if len(b.Processes) > 0 {
		return b.Processes[0].PID
	}
	return int(^uint(0) >> 1) // max int
}

func sortBindings(bs []model.Binding) {
	sort.SliceStable(bs, func(i, j int) bool {
		a, b := bs[i], bs[j]
		if a.Socket.Local.Port != b.Socket.Local.Port {
			return a.Socket.Local.Port < b.Socket.Local.Port
		}
		if a.Socket.Proto != b.Socket.Proto {
			return a.Socket.Proto < b.Socket.Proto
		}
		aLoc, bLoc := a.Socket.Local.String(), b.Socket.Local.String()
		if aLoc != bLoc {
			return aLoc < bLoc
		}
		if a.Socket.State != b.Socket.State {
			return a.Socket.State < b.Socket.State
		}
		return firstPID(a) < firstPID(b)
	})
}
