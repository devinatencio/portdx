package darwin

import (
	"net/netip"
	"testing"
	"time"

	"portdx/internal/model"
)

func TestResolveStateUDP(t *testing.T) {
	remote := model.Addr{IP: netip.MustParseAddr("142.251.157.119"), Port: 443}
	bound := model.Addr{}
	if got := resolveState(model.UDP, "", remote); got != model.Established {
		t.Errorf("connected UDP state = %s, want ESTABLISHED", got)
	}
	if got := resolveState(model.UDP, model.Listen, remote); got != model.Established {
		t.Errorf("connected UDP with LISTEN label = %s, want ESTABLISHED", got)
	}
	if got := resolveState(model.UDP, "", bound); got != model.Listen {
		t.Errorf("bound UDP state = %s, want LISTEN", got)
	}
}

func TestResolveStateTCP(t *testing.T) {
	if got := resolveState(model.TCP, model.Listen, model.Addr{}); got != model.Listen {
		t.Errorf("TCP state = %s, want LISTEN", got)
	}
	if got := resolveState(model.TCP, "", model.Addr{}); got != model.Unknown {
		t.Errorf("unknown TCP state = %s, want UNKNOWN", got)
	}
}

func TestParseOneAddr(t *testing.T) {
	tests := []struct {
		in     string
		family model.Family
		want   string
	}{
		{"127.0.0.1:3000", model.V4, "127.0.0.1:3000"},
		{"*:8080", model.V4, "0.0.0.0:8080"},
		{"*:8080", model.V6, "[::]:8080"},
		{"[::1]:3000", model.V6, "[::1]:3000"},
		{"[::]:3000", model.V6, "[::]:3000"},
	}
	for _, tt := range tests {
		got := parseOneAddr(tt.in, tt.family)
		if got.String() != tt.want {
			t.Errorf("parseOneAddr(%q, %s) = %s, want %s", tt.in, tt.family, got, tt.want)
		}
	}
}

func TestParseLsofName(t *testing.T) {
	local, remote := parseLsofName("127.0.0.1:3000->127.0.0.1:54321", model.V4)
	if local.String() != "127.0.0.1:3000" {
		t.Errorf("local = %s", local)
	}
	if remote.String() != "127.0.0.1:54321" {
		t.Errorf("remote = %s", remote)
	}
}

func TestParseElapsed(t *testing.T) {
	tests := []struct {
		in   string
		want time.Duration
	}{
		{"05:30", 5*time.Minute + 30*time.Second},
		{"02:14:03", 2*time.Hour + 14*time.Minute + 3*time.Second},
		{"3-01:02:03", 3*24*time.Hour + 1*time.Hour + 2*time.Minute + 3*time.Second},
	}
	for _, tt := range tests {
		if got := parseElapsed(tt.in); got != tt.want {
			t.Errorf("parseElapsed(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
}
