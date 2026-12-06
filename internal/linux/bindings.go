package linux

import (
	"context"
	"os"
	"sort"

	"portdx/internal/model"
)

// Bindings enumerates sockets and resolves their owning processes.
func Bindings(ctx context.Context, opt model.Options) ([]model.Binding, error) {
	sockets, err := enumerate(opt)
	if err != nil {
		return nil, err
	}
	owners, err := ScanOwners()
	if err != nil {
		return nil, err
	}

	cache := make(map[int]model.Process)
	out := make([]model.Binding, 0, len(sockets))
	for _, socket := range sockets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		binding := model.Binding{Socket: socket}
		if socket.Inode == 0 {
			// TIME_WAIT and friends have no owning file descriptor.
			out = append(out, binding)
			continue
		}

		pids := append([]int(nil), owners[socket.Inode]...)
		sort.Ints(pids)
		for _, pid := range pids {
			p, ok := cache[pid]
			if !ok {
				got, err := ReadProcess(pid)
				if err != nil {
					binding.Hidden = true
					continue
				}
				p = got
				cache[pid] = p
			}
			binding.Processes = append(binding.Processes, p)
		}
		if len(binding.Processes) == 0 {
			binding.Hidden = true
			if socket.UIDSet {
				binding.HiddenUser = lookupUser(socket.UID)
				euid := uint32(os.Geteuid())
				binding.HiddenDenied = euid != 0 && socket.UID != euid
			}
		}
		binding.Shared = len(binding.Processes) > 1
		out = append(out, binding)
	}
	return out, nil
}

// enumerate picks the socket table backend. In auto mode netlink is tried
// first and /proc is the fallback, which keeps portdx working on old kernels,
// restricted containers, and kernels built without INET_DIAG.
func enumerate(opt model.Options) ([]model.Socket, error) {
	switch opt.Backend {
	case "proc":
		return Sockets(opt)
	case "netlink":
		return netlinkSockets(opt)
	default: // "", "auto"
		sockets, err := netlinkSockets(opt)
		if err == nil {
			return sockets, nil
		}
		return Sockets(opt)
	}
}
