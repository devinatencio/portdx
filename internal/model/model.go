// Package model defines the platform-neutral view of sockets and processes
// that every backend produces.
package model

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
	"time"
)

// Proto is a transport protocol.
type Proto uint8

const (
	TCP Proto = iota
	UDP
)

func (p Proto) String() string {
	if p == UDP {
		return "udp"
	}
	return "tcp"
}

// Family is an address family.
type Family uint8

const (
	V4 Family = iota
	V6
)

func (f Family) String() string {
	if f == V6 {
		return "v6"
	}
	return "v4"
}

// State is a TCP state. UDP sockets use Listen for bound sockets.
type State string

const (
	Established State = "ESTABLISHED"
	SynSent     State = "SYN_SENT"
	SynRecv     State = "SYN_RECV"
	FinWait1    State = "FIN_WAIT1"
	FinWait2    State = "FIN_WAIT2"
	TimeWait    State = "TIME_WAIT"
	Close       State = "CLOSE"
	CloseWait   State = "CLOSE_WAIT"
	LastAck     State = "LAST_ACK"
	Listen      State = "LISTEN"
	Closing     State = "CLOSING"
	Unknown     State = "UNKNOWN"
)

// Addr is an IP address and port.
type Addr struct {
	IP   netip.Addr
	Port uint16
}

func (a Addr) String() string {
	if !a.IP.IsValid() {
		return fmt.Sprintf(":%d", a.Port)
	}
	return netip.AddrPortFrom(a.IP, a.Port).String()
}

// Socket is one kernel socket.
type Socket struct {
	Proto  Proto
	Family Family
	Local  Addr
	Remote Addr
	State  State
	Inode  uint64
	UID    uint32
	UIDSet bool
}

// Process is the owner of one or more sockets.
type Process struct {
	PID   int
	PPID  int
	UID   uint32
	User  string
	Cmd   string
	Cwd   string
	Start time.Time
}

// Age returns how long the process has been running. It clamps negative
// values (clock skew) to zero.
func (p Process) Age(now time.Time) time.Duration {
	if p.Start.IsZero() || now.Before(p.Start) {
		return 0
	}
	return now.Sub(p.Start)
}

// DisplayName is a short, human-readable name for tables: the app bundle name
// when the command line references one, otherwise the executable basename.
func (p Process) DisplayName() string {
	return ShortCommand(p.Cmd)
}

// ShortCommand extracts a scannable name from a full command line. On macOS a
// path like "/Applications/Studio.app/Contents/MacOS/Studio" becomes "Studio";
// elsewhere "/usr/bin/python3 -m http.server" becomes "python3".
func ShortCommand(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	if strings.HasPrefix(cmd, "[") {
		return cmd // kernel thread
	}

	lower := strings.ToLower(cmd)
	if i := strings.Index(lower, ".app/"); i >= 0 {
		if name := strings.TrimSpace(filepath.Base(cmd[:i])); name != "" && name != "." {
			return name
		}
	}

	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return cmd
	}
	name := strings.Trim(fields[0], `"'`)
	if name == "" {
		return cmd
	}
	return filepath.Base(name)
}

// Geo is optional geographic and network-owner information for a remote IP.
type Geo struct {
	Country     string  `json:"country,omitempty"`
	CountryName string  `json:"country_name,omitempty"`
	Region      string  `json:"region,omitempty"`
	City        string  `json:"city,omitempty"`
	ASN         uint    `json:"asn,omitempty"`
	Org         string  `json:"org,omitempty"`
	Latitude    float64 `json:"latitude,omitempty"`
	Longitude   float64 `json:"longitude,omitempty"`
}

// Location returns "US (United States) · CA · San Francisco" style data.
func (g *Geo) Location() string {
	if g == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	if g.Country != "" {
		country := g.Country
		if g.CountryName != "" {
			country += " (" + g.CountryName + ")"
		}
		parts = append(parts, country)
	} else if g.CountryName != "" {
		parts = append(parts, g.CountryName)
	}
	if g.Region != "" {
		parts = append(parts, g.Region)
	}
	if g.City != "" {
		parts = append(parts, g.City)
	}
	return strings.Join(parts, " · ")
}

// Network returns "AS15169 Google LLC" style data.
func (g *Geo) Network() string {
	if g == nil || g.ASN == 0 {
		return ""
	}
	network := fmt.Sprintf("AS%d", g.ASN)
	if g.Org != "" {
		network += " " + g.Org
	}
	return network
}

// Short returns a compact country + network-owner note. It falls back to the
// ASN when the organization name is unavailable.
func (g *Geo) Short() string {
	if g == nil {
		return ""
	}
	parts := make([]string, 0, 2)
	if g.Country != "" {
		parts = append(parts, g.Country)
	}
	switch {
	case g.Org != "":
		parts = append(parts, g.Org)
	case g.ASN != 0:
		parts = append(parts, fmt.Sprintf("AS%d", g.ASN))
	}
	return strings.Join(parts, " · ")
}

// Binding joins a socket to the processes that own it. Processes is empty
// when the socket has no owner (for example TIME_WAIT) or when ownership is
// hidden by permissions (Hidden is set).
//
// A Binding is a logical listener: ReusePort is set when several sockets share
// one endpoint via SO_REUSEPORT, DualStack when an IPv4 and IPv6 wildcard were
// collapsed into one row, and Shared when one socket inode is held by several
// PIDs (a forked server). GroupSize is the number of underlying sockets.
type Binding struct {
	Socket    Socket
	Processes []Process
	Hidden    bool
	// RemoteHost is an optional reverse-DNS name for Socket.Remote, filled in
	// only when reverse lookup was requested.
	RemoteHost string
	// Geo is optional GeoIP data for Socket.Remote, filled in only when a
	// GeoIP database is configured and found.
	Geo *Geo
	// HiddenUser is the socket's owning user when the PID is hidden from us.
	HiddenUser string
	// HiddenDenied is set when the owner is another user and we could not read
	// its /proc/PID/fd table. Running as root usually resolves the PID.
	HiddenDenied bool
	Shared       bool
	ReusePort    bool
	DualStack    bool
	GroupSize    int
	Hint         string // set when the owner looks like a port forwarder/proxy

	// Connection counts for a listening socket, filled in by the service pass.
	Conns     int
	CloseWait int
	TimeWait  int
}

// Options controls which sockets a backend enumerates.
type Options struct {
	UDP     bool
	Backend string // "", "auto", "netlink", "proc", "lsof"
}
