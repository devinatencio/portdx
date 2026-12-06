package linux

import (
	"encoding/binary"
	"net/netip"

	"portdx/internal/model"
)

// Linux sock_diag constants. We define them locally instead of importing
// syscall's per-architecture tables because syscall.NETLINK_SOCK_DIAG is
// missing on some architectures (notably amd64); NETLINK_INET_DIAG is the
// stable alias for the same protocol family.
const (
	afInet  = 2
	afInet6 = 10

	ipprotoTCP = 6
	ipprotoUDP = 17

	sockDiagByFamily = 20

	nlmFRequest = 0x1
	nlmFDump    = 0x300

	nlmsgError = 0x2
	nlmsgDone  = 0x3

	nlmsgHdrLen    = 16
	inetDiagReqLen = 56 // req prefix (8) + inet_diag_sockid (48)
	inetDiagMsgLen = 72
)

// buildDiagRequest constructs a SOCK_DIAG_BY_FAMILY dump request:
//
//	struct nlmsghdr          (16 bytes)
//	struct inet_diag_req_v2  (56 bytes)
//
// The sockid is left zeroed: a dump request asks for every socket.
func buildDiagRequest(family, proto uint8, seq uint32) []byte {
	b := make([]byte, nlmsgHdrLen+inetDiagReqLen)
	binary.LittleEndian.PutUint32(b[0:4], uint32(len(b)))
	binary.LittleEndian.PutUint16(b[4:6], sockDiagByFamily)
	binary.LittleEndian.PutUint16(b[6:8], nlmFRequest|nlmFDump)
	binary.LittleEndian.PutUint32(b[8:12], seq)
	// b[12:16] is the netlink port ID; zero asks the kernel to assign one.

	payload := b[nlmsgHdrLen:]
	payload[0] = family
	payload[1] = proto
	// payload[2] = idiag_ext, payload[3] = pad
	binary.LittleEndian.PutUint32(payload[4:8], ^uint32(0)) // all TCP states
	// payload[8:56] is inet_diag_sockid, already zeroed.

	return b
}

// parseDiagMsg decodes the fixed part of an inet_diag_msg. The address fields
// are in network byte order, so the raw bytes can be copied straight into
// netip arrays.
func parseDiagMsg(data []byte, proto model.Proto) (model.Socket, bool) {
	if len(data) < inetDiagMsgLen {
		return model.Socket{}, false
	}

	family := data[0]
	tcpState := data[1]
	sport := binary.BigEndian.Uint16(data[4:6])
	dport := binary.BigEndian.Uint16(data[6:8])
	src := data[8:24]
	dst := data[24:40]
	// inet_diag_msg stores ports and addresses in network byte order, but
	// idiag_uid and idiag_inode are host-native integers. Reading the inode as
	// big-endian on x86/arm64 byte-swaps it and breaks the /proc fd join.
	uid := binary.NativeEndian.Uint32(data[64:68])
	inode := binary.NativeEndian.Uint32(data[68:72])

	fam := model.V4
	if family == afInet6 {
		fam = model.V6
	}

	local := model.Addr{Port: sport}
	remote := model.Addr{Port: dport}
	if fam == model.V4 {
		var a [4]byte
		copy(a[:], src[:4])
		local.IP = netip.AddrFrom4(a)
		copy(a[:], dst[:4])
		remote.IP = netip.AddrFrom4(a)
	} else {
		var a [16]byte
		copy(a[:], src)
		local.IP = netip.AddrFrom16(a)
		copy(a[:], dst)
		remote.IP = netip.AddrFrom16(a)
	}

	state, ok := stateByCode[tcpState]
	if !ok {
		state = model.Unknown
	}
	if proto == model.UDP {
		// UDP has no TCP state machine: a bound socket with no peer is the
		// equivalent of LISTEN; a connected one has a destination port.
		switch {
		case dport != 0:
			state = model.Established
		case sport != 0:
			state = model.Listen
		default:
			state = model.Unknown
		}
	}

	return model.Socket{
		Proto:  proto,
		Family: fam,
		Local:  local,
		Remote: remote,
		State:  state,
		Inode:  uint64(inode),
		UID:    uid,
		UIDSet: true,
	}, true
}
