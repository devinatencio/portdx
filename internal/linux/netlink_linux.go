//go:build linux

package linux

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"

	"portdx/internal/model"
)

type diagRequest struct {
	family uint8
	proto  uint8
	mproto model.Proto
}

// netlinkSockets enumerates TCP (and optionally UDP) sockets with
// NETLINK_SOCK_DIAG. It is a single kernel dump per family/protocol instead of
// parsing the /proc text interface.
func netlinkSockets(opt model.Options) ([]model.Socket, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_INET_DIAG)
	if err != nil {
		return nil, fmt.Errorf("netlink socket: %w", err)
	}
	defer syscall.Close(fd)

	sa := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}
	if err := syscall.Bind(fd, sa); err != nil {
		return nil, fmt.Errorf("netlink bind: %w", err)
	}

	requests := []diagRequest{
		{afInet, ipprotoTCP, model.TCP},
		{afInet6, ipprotoTCP, model.TCP},
	}
	if opt.UDP {
		requests = append(requests,
			diagRequest{afInet, ipprotoUDP, model.UDP},
			diagRequest{afInet6, ipprotoUDP, model.UDP},
		)
	}

	var out []model.Socket
	for i, req := range requests {
		socks, err := dumpDiag(fd, sa, req, uint32(i+1))
		if err != nil {
			// IPv6 may be disabled in a container or namespace.
			if errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT) {
				continue
			}
			return nil, err
		}
		out = append(out, socks...)
	}
	return out, nil
}

func dumpDiag(fd int, sa *syscall.SockaddrNetlink, req diagRequest, seq uint32) ([]model.Socket, error) {
	msg := buildDiagRequest(req.family, req.proto, seq)
	if err := syscall.Sendto(fd, msg, 0, sa); err != nil {
		return nil, fmt.Errorf("netlink send: %w", err)
	}

	buf := make([]byte, 64*1024)
	var out []model.Socket
	for {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return nil, fmt.Errorf("netlink recv: %w", err)
		}

		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return nil, fmt.Errorf("parse netlink: %w", err)
		}

		done := false
		for _, m := range msgs {
			if m.Header.Seq != seq {
				continue
			}
			switch m.Header.Type {
			case nlmsgDone:
				done = true
			case nlmsgError:
				if len(m.Data) >= 4 {
					code := int32(binary.LittleEndian.Uint32(m.Data[:4]))
					if code != 0 {
						return nil, fmt.Errorf("netlink diag: %w", syscall.Errno(-code))
					}
				}
				done = true
			default:
				if socket, ok := parseDiagMsg(m.Data, req.mproto); ok {
					out = append(out, socket)
				}
			}
		}
		if done {
			break
		}
	}
	return out, nil
}
