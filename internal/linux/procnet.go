package linux

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"portdx/internal/model"
)

// stateByCode maps the hex state field in /proc/net/{tcp,udp} to a State.
// See include/net/tcp_states.h in the kernel.
var stateByCode = map[uint8]model.State{
	0x01: model.Established,
	0x02: model.SynSent,
	0x03: model.SynRecv,
	0x04: model.FinWait1,
	0x05: model.FinWait2,
	0x06: model.TimeWait,
	0x07: model.Close,
	0x08: model.CloseWait,
	0x09: model.LastAck,
	0x0A: model.Listen,
	0x0B: model.Closing,
}

type netFile struct {
	path   string
	proto  model.Proto
	family model.Family
}

// Sockets enumerates sockets from the /proc net tables. This is the pure-Zig-
// equivalent "read the kernel's text interface" path: no netlink, no C.
func Sockets(opt model.Options) ([]model.Socket, error) {
	files := []netFile{
		{"/proc/net/tcp", model.TCP, model.V4},
		{"/proc/net/tcp6", model.TCP, model.V6},
	}
	if opt.UDP {
		files = append(files,
			netFile{"/proc/net/udp", model.UDP, model.V4},
			netFile{"/proc/net/udp6", model.UDP, model.V6},
		)
	}

	var out []model.Socket
	for _, f := range files {
		socks, err := readProcNet(f.path, f.proto, f.family)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		out = append(out, socks...)
	}
	return out, nil
}

func readProcNet(path string, proto model.Proto, family model.Family) ([]model.Socket, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return nil, sc.Err() // consume the header
	}

	var out []model.Socket
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		socket, err := parseProcNetLine(line, proto, family)
		if err != nil {
			continue // skip malformed rows rather than failing the listing
		}
		out = append(out, socket)
	}
	return out, sc.Err()
}

func parseProcNetLine(line string, proto model.Proto, family model.Family) (model.Socket, error) {
	var socket model.Socket

	fields := strings.Fields(line)
	// sl local_address rem_address st tx:rx tr:tm retrnsmt uid timeout inode ...
	if len(fields) < 10 {
		return socket, fmt.Errorf("short /proc/net row: %q", line)
	}

	local, err := parseAddrPort(fields[1], family)
	if err != nil {
		return socket, fmt.Errorf("local address: %w", err)
	}
	remote, err := parseAddrPort(fields[2], family)
	if err != nil {
		return socket, fmt.Errorf("remote address: %w", err)
	}
	code, err := strconv.ParseUint(fields[3], 16, 8)
	if err != nil {
		return socket, fmt.Errorf("state %q: %w", fields[3], err)
	}
	uid, err := strconv.ParseUint(fields[7], 10, 32)
	if err != nil {
		return socket, fmt.Errorf("uid %q: %w", fields[7], err)
	}
	inode, err := strconv.ParseUint(fields[9], 10, 64)
	if err != nil {
		return socket, fmt.Errorf("inode %q: %w", fields[9], err)
	}

	state, ok := stateByCode[uint8(code)]
	if !ok {
		state = model.Unknown
	}

	return model.Socket{
		Proto:  proto,
		Family: family,
		Local:  local,
		Remote: remote,
		State:  state,
		Inode:  inode,
		UID:    uint32(uid),
		UIDSet: true,
	}, nil
}

func parseAddrPort(s string, family model.Family) (model.Addr, error) {
	var addr model.Addr

	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return addr, fmt.Errorf("missing port in %q", s)
	}
	hexAddr, hexPort := s[:i], s[i+1:]

	port, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return addr, fmt.Errorf("port %q: %w", hexPort, err)
	}
	addr.Port = uint16(port)

	if family == model.V6 {
		addr.IP, err = parseHexAddr16(hexAddr)
	} else {
		addr.IP, err = parseHexAddr4(hexAddr)
	}
	if err != nil {
		return addr, err
	}
	return addr, nil
}

// parseHexAddr4 decodes /proc's little-endian 32-bit IPv4 representation.
func parseHexAddr4(s string) (netip.Addr, error) {
	if len(s) != 8 {
		return netip.Addr{}, fmt.Errorf("bad IPv4 address %q", s)
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return netip.Addr{}, err
	}
	var a [4]byte
	a[0], a[1], a[2], a[3] = b[3], b[2], b[1], b[0]
	return netip.AddrFrom4(a), nil
}

// parseHexAddr16 decodes four little-endian 32-bit words.
func parseHexAddr16(s string) (netip.Addr, error) {
	if len(s) != 32 {
		return netip.Addr{}, fmt.Errorf("bad IPv6 address %q", s)
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return netip.Addr{}, err
	}
	var a [16]byte
	for i := 0; i < 16; i += 4 {
		a[i+0], a[i+1], a[i+2], a[i+3] = b[i+3], b[i+2], b[i+1], b[i+0]
	}
	return netip.AddrFrom16(a), nil
}
