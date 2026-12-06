package group

import (
	"net/netip"
	"testing"

	"portdx/internal/model"
)

func listen(proto model.Proto, family model.Family, ip string, port uint16, pid int) model.Binding {
	return model.Binding{
		Socket: model.Socket{
			Proto:  proto,
			Family: family,
			Local:  model.Addr{IP: netip.MustParseAddr(ip), Port: port},
			State:  model.Listen,
		},
		Processes: []model.Process{{PID: pid, User: "u", Cmd: "cmd"}},
	}
}

func TestReusePortSiblingsCollapse(t *testing.T) {
	out := Bindings([]model.Binding{
		listen(model.TCP, model.V4, "0.0.0.0", 8080, 2),
		listen(model.TCP, model.V4, "0.0.0.0", 8080, 1),
		listen(model.TCP, model.V4, "0.0.0.0", 8080, 3),
	})

	if len(out) != 1 {
		t.Fatalf("got %d bindings, want 1", len(out))
	}
	b := out[0]
	if !b.ReusePort {
		t.Error("ReusePort = false, want true")
	}
	if b.GroupSize != 3 {
		t.Errorf("GroupSize = %d, want 3", b.GroupSize)
	}
	if len(b.Processes) != 3 {
		t.Fatalf("got %d processes, want 3", len(b.Processes))
	}
	for i, want := range []int{1, 2, 3} {
		if b.Processes[i].PID != want {
			t.Errorf("process[%d].PID = %d, want %d", i, b.Processes[i].PID, want)
		}
	}
}

func TestHiddenReusePortKeepsOwner(t *testing.T) {
	a := model.Binding{
		Socket:       model.Socket{Proto: model.TCP, Family: model.V4, Local: model.Addr{IP: netip.MustParseAddr("0.0.0.0"), Port: 443}, State: model.Listen},
		Hidden:       true,
		HiddenUser:   "root",
		HiddenDenied: true,
	}
	b := a
	b.Socket.Local.Port = 443

	out := Bindings([]model.Binding{a, b})
	if len(out) != 1 {
		t.Fatalf("got %d bindings, want 1", len(out))
	}
	if !out[0].Hidden || out[0].HiddenUser != "root" || !out[0].HiddenDenied {
		t.Errorf("hidden metadata = %+v, want root/denied", out[0])
	}
}

func TestDualStackWildcardCollapse(t *testing.T) {
	out := Bindings([]model.Binding{
		listen(model.TCP, model.V4, "0.0.0.0", 7000, 42),
		listen(model.TCP, model.V6, "::", 7000, 42),
	})

	if len(out) != 1 {
		t.Fatalf("got %d bindings, want 1", len(out))
	}
	b := out[0]
	if !b.DualStack {
		t.Error("DualStack = false, want true")
	}
	if b.ReusePort {
		t.Error("ReusePort = true, want false for a plain dual-stack pair")
	}
	if b.GroupSize != 2 {
		t.Errorf("GroupSize = %d, want 2", b.GroupSize)
	}
	if b.Socket.Family != model.V6 || b.Socket.Local.String() != "[::]:7000" {
		t.Errorf("representative = %s, want [::]:7000", b.Socket.Local)
	}
}

func TestDualStackRequiresWildcards(t *testing.T) {
	out := Bindings([]model.Binding{
		listen(model.TCP, model.V4, "127.0.0.1", 7000, 42),
		listen(model.TCP, model.V6, "::1", 7000, 42),
	})
	if len(out) != 2 {
		t.Fatalf("got %d bindings, want 2 (specific addresses are distinct)", len(out))
	}
}

func TestDifferentPortsNotGrouped(t *testing.T) {
	out := Bindings([]model.Binding{
		listen(model.TCP, model.V4, "0.0.0.0", 3000, 1),
		listen(model.TCP, model.V4, "0.0.0.0", 3001, 2),
	})
	if len(out) != 2 {
		t.Fatalf("got %d bindings, want 2", len(out))
	}
}

func TestDifferentProtocolsNotGrouped(t *testing.T) {
	out := Bindings([]model.Binding{
		listen(model.TCP, model.V4, "0.0.0.0", 53, 1),
		listen(model.UDP, model.V4, "0.0.0.0", 53, 1),
	})
	if len(out) != 2 {
		t.Fatalf("got %d bindings, want 2", len(out))
	}
}

func TestSharedSocketPreserved(t *testing.T) {
	b := listen(model.TCP, model.V4, "0.0.0.0", 8000, 1)
	b.Shared = true
	b.Processes = append(b.Processes, model.Process{PID: 2, User: "u", Cmd: "cmd"})

	out := Bindings([]model.Binding{b})
	if len(out) != 1 {
		t.Fatalf("got %d bindings, want 1", len(out))
	}
	if !out[0].Shared {
		t.Error("Shared = false, want true")
	}
	if out[0].GroupSize != 1 {
		t.Errorf("GroupSize = %d, want 1 (one socket)", out[0].GroupSize)
	}
}

func TestEstablishedConnectionsNotGrouped(t *testing.T) {
	a := listen(model.TCP, model.V4, "127.0.0.1", 3000, 1)
	a.Socket.State = model.Established
	a.Socket.Remote = model.Addr{IP: netip.MustParseAddr("127.0.0.1"), Port: 40000}
	b := listen(model.TCP, model.V4, "127.0.0.1", 3000, 1)
	b.Socket.State = model.Established
	b.Socket.Remote = model.Addr{IP: netip.MustParseAddr("127.0.0.1"), Port: 40001}

	out := Bindings([]model.Binding{a, b})
	if len(out) != 2 {
		t.Fatalf("got %d bindings, want 2 established connections", len(out))
	}
}

func TestSortByPort(t *testing.T) {
	out := Bindings([]model.Binding{
		listen(model.TCP, model.V4, "0.0.0.0", 9000, 1),
		listen(model.TCP, model.V4, "0.0.0.0", 3000, 2),
	})
	if out[0].Socket.Local.Port != 3000 || out[1].Socket.Local.Port != 9000 {
		t.Fatalf("ports = %d, %d; want 3000, 9000", out[0].Socket.Local.Port, out[1].Socket.Local.Port)
	}
}
