package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"portdx/internal/cli"
	"portdx/internal/model"
	"portdx/internal/resolve"
)

// TestMain doubles as a helper process: when PORTDX_HELPER=1 the test binary
// listens on an ephemeral port and blocks, so the parent test can find and
// kill a real listener.
func TestMain(m *testing.M) {
	if os.Getenv("PORTDX_HELPER") != "" {
		helperListener()
		return
	}
	os.Exit(m.Run())
}

func helperListener() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper:", err)
		os.Exit(2)
	}
	fmt.Println(ln.Addr().(*net.TCPAddr).Port)
	_ = os.Stdout.Sync()
	// Keep the runtime's deadlock detector happy: select{} with no other
	// goroutines is reported as a deadlock, so sleep in a loop instead.
	for {
		time.Sleep(time.Hour)
	}
}

func TestInspectFindsListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		bindings, err := resolve.Bindings(context.Background(), model.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bindings {
			if b.Socket.Local.Port != port || b.Socket.State != model.Listen {
				continue
			}
			for _, p := range b.Processes {
				if p.PID == os.Getpid() {
					return
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("listener on :%d with our PID was not found", port)
}

func TestLinuxBackendsFindListener(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	for _, backend := range []string{"netlink", "proc"} {
		t.Run(backend, func(t *testing.T) {
			deadline := time.Now().Add(5 * time.Second)
			for {
				bindings, err := resolve.Bindings(context.Background(), model.Options{Backend: backend})
				if err != nil {
					t.Fatalf("backend %s: %v", backend, err)
				}
				for _, b := range bindings {
					if b.Socket.Local.Port != port || b.Socket.State != model.Listen {
						continue
					}
					for _, p := range b.Processes {
						if p.PID == os.Getpid() {
							return
						}
					}
				}
				if time.Now().After(deadline) {
					t.Fatalf("backend %s did not find listener on :%d", backend, port)
				}
				time.Sleep(100 * time.Millisecond)
			}
		})
	}
}

func TestDockerProxyHint(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Args = []string{
		"docker-proxy",
		"-proto", "tcp",
		"-host-ip", "0.0.0.0",
		"-host-port", "0",
		"-container-ip", "172.17.0.2",
		"-container-port", "80",
	}
	cmd.Env = append(os.Environ(), "PORTDX_HELPER=dockerproxy")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()

	sc := bufio.NewScanner(stdout)
	if !sc.Scan() {
		t.Fatal("helper did not report a port")
	}
	port, err := strconv.Atoi(strings.TrimSpace(sc.Text()))
	if err != nil {
		t.Fatalf("helper port: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		bindings, err := resolve.Bindings(context.Background(), model.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bindings {
			if b.Socket.Local.Port != uint16(port) || b.Socket.State != model.Listen {
				continue
			}
			if !strings.Contains(b.Hint, "docker-proxy") || !strings.Contains(b.Hint, "172.17.0.2:80") {
				t.Fatalf("hint = %q, want docker-proxy target 172.17.0.2:80", b.Hint)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper listener on :%d not found", port)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestKillFreesPort(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "PORTDX_HELPER=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()

	sc := bufio.NewScanner(stdout)
	if !sc.Scan() {
		t.Fatal("helper did not report a port")
	}
	port, err := strconv.Atoi(strings.TrimSpace(sc.Text()))
	if err != nil {
		t.Fatalf("helper port: %v", err)
	}

	opt := cli.Options{
		Ports:   []cli.PortRange{{Lo: uint16(port), Hi: uint16(port)}},
		Kill:    true,
		Force:   true,
		Quiet:   true,
		Signal:  "TERM",
		Timeout: 2 * time.Second,
		Backend: "auto",
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		busy, err := portBusy(context.Background(), opt)
		if err == nil && busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("helper listener never became visible")
		}
		time.Sleep(100 * time.Millisecond)
	}

	if code := kill(context.Background(), opt); code != 0 {
		t.Fatalf("kill returned exit code %d", code)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("helper did not exit after SIGTERM")
	}
}

func groupingBinding(port uint16, state model.State, remotePort uint16) model.Binding {
	remote := model.Addr{}
	if remotePort != 0 {
		remote = model.Addr{IP: netip.MustParseAddr("10.0.0.5"), Port: remotePort}
	}
	return model.Binding{
		Socket: model.Socket{
			Proto:  model.TCP,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("0.0.0.0"), Port: port},
			Remote: remote,
			State:  state,
		},
	}
}

func TestSelectBindingsGroupsListenersFirst(t *testing.T) {
	all := []model.Binding{
		groupingBinding(55478, model.Established, 443),
		groupingBinding(443, model.Listen, 0),
		groupingBinding(37064, model.Established, 443),
		groupingBinding(22, model.Listen, 0),
		groupingBinding(80, model.Listen, 0),
		groupingBinding(37064, model.CloseWait, 8443),
	}

	shown, _ := selectBindings(all, cli.Options{All: true, Connections: true})
	if len(shown) != len(all) {
		t.Fatalf("shown = %d rows, want %d", len(shown), len(all))
	}

	wantListeners := []uint16{22, 80, 443}
	for i, want := range wantListeners {
		if shown[i].Socket.State != model.Listen || shown[i].Socket.Local.Port != want {
			t.Errorf("row %d = %d/%s, want listener :%d", i, shown[i].Socket.Local.Port, shown[i].Socket.State, want)
		}
	}
	for i := len(wantListeners); i < len(shown); i++ {
		if shown[i].Socket.State == model.Listen {
			t.Errorf("row %d is a listener after the listener section", i)
		}
	}
	if got := [3]uint16{shown[3].Socket.Local.Port, shown[4].Socket.Local.Port, shown[5].Socket.Local.Port}; got != [3]uint16{37064, 37064, 55478} {
		t.Errorf("connection order = %v, want [37064 37064 55478]", got)
	}
	if shown[3].Socket.State != model.Established || shown[4].Socket.State != model.CloseWait {
		t.Errorf("connections not ordered by state: %s then %s", shown[3].Socket.State, shown[4].Socket.State)
	}
}
