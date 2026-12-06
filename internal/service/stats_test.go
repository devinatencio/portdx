package service

import (
	"net/netip"
	"testing"

	"portdx/internal/model"
)

func bind(state model.State, proto model.Proto, port uint16, remotePort uint16) model.Binding {
	return model.Binding{
		Socket: model.Socket{
			Proto:  proto,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("127.0.0.1"), Port: port},
			Remote: model.Addr{IP: netip.MustParseAddr("10.0.0.5"), Port: remotePort},
			State:  state,
		},
	}
}

func TestApplyCountsPerListener(t *testing.T) {
	out := Apply([]model.Binding{
		bind(model.Listen, model.TCP, 8080, 0),
		bind(model.Established, model.TCP, 8080, 50001),
		bind(model.Established, model.TCP, 8080, 50002),
		bind(model.CloseWait, model.TCP, 8080, 50003),
		bind(model.TimeWait, model.TCP, 8080, 50004),
		bind(model.Established, model.TCP, 9090, 50005),
		bind(model.Established, model.UDP, 8080, 50006),
	})

	listener := out[0]
	if listener.Conns != 2 {
		t.Errorf("Conns = %d, want 2", listener.Conns)
	}
	if listener.CloseWait != 1 {
		t.Errorf("CloseWait = %d, want 1", listener.CloseWait)
	}
	if listener.TimeWait != 1 {
		t.Errorf("TimeWait = %d, want 1", listener.TimeWait)
	}
}

func TestApplyLeavesOtherPortsAndProtocolsAlone(t *testing.T) {
	out := Apply([]model.Binding{
		bind(model.Listen, model.TCP, 8080, 0),
		bind(model.Listen, model.TCP, 9090, 0),
		bind(model.Listen, model.UDP, 8080, 0),
		bind(model.Established, model.TCP, 8080, 50001),
		bind(model.Established, model.TCP, 9090, 50002),
		bind(model.Established, model.UDP, 8080, 50003),
	})

	for _, b := range out[:3] {
		if b.Conns != 1 {
			t.Errorf("listener %s:%d Conns = %d, want 1", b.Socket.Proto, b.Socket.Local.Port, b.Conns)
		}
	}
}

func TestApplyNoConnections(t *testing.T) {
	out := Apply([]model.Binding{bind(model.Listen, model.TCP, 3000, 0)})
	if out[0].Conns != 0 || out[0].CloseWait != 0 || out[0].TimeWait != 0 {
		t.Errorf("want zero counts, got %+v", out[0])
	}
}
