//go:build linux

package main

import (
	"context"
	"fmt"
	"net"
	"syscall"
	"testing"
	"time"

	"portdx/internal/model"
	"portdx/internal/resolve"
)

// Linux defines SO_REUSEPORT as 15, but Go's syscall tables don't expose the
// constant on every architecture (amd64 among them), so name it explicitly.
const soReusePort = 15

// TestLinuxReusePortGrouping exercises the whole path: two sockets bound to the
// same endpoint with SO_REUSEPORT, enumerated via netlink, should collapse into
// one logical binding with ReusePort set.
func TestLinuxReusePortGrouping(t *testing.T) {
	lc := net.ListenConfig{Control: func(network, address string, c syscall.RawConn) error {
		var setErr error
		if err := c.Control(func(fd uintptr) {
			setErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soReusePort, 1)
		}); err != nil {
			return err
		}
		return setErr
	}}

	first, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	port := first.Addr().(*net.TCPAddr).Port

	second, err := lc.Listen(context.Background(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		bindings, err := resolve.Bindings(context.Background(), model.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bindings {
			if b.Socket.Local.Port == uint16(port) && b.Socket.State == model.Listen && b.ReusePort && b.GroupSize >= 2 {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("reuseport group on :%d was not detected", port)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
