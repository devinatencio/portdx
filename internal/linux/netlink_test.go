package linux

import (
	"encoding/binary"
	"testing"

	"portdx/internal/model"
)

func TestBuildDiagRequest(t *testing.T) {
	b := buildDiagRequest(afInet, ipprotoTCP, 7)

	if len(b) != nlmsgHdrLen+inetDiagReqLen {
		t.Fatalf("len = %d, want %d", len(b), nlmsgHdrLen+inetDiagReqLen)
	}
	if got := binary.LittleEndian.Uint32(b[0:4]); got != uint32(len(b)) {
		t.Errorf("nlmsg_len = %d, want %d", got, len(b))
	}
	if got := binary.LittleEndian.Uint16(b[4:6]); got != sockDiagByFamily {
		t.Errorf("nlmsg_type = %d, want %d", got, sockDiagByFamily)
	}
	if got := binary.LittleEndian.Uint16(b[6:8]); got != nlmFRequest|nlmFDump {
		t.Errorf("nlmsg_flags = %#x, want %#x", got, nlmFRequest|nlmFDump)
	}
	if got := binary.LittleEndian.Uint32(b[8:12]); got != 7 {
		t.Errorf("nlmsg_seq = %d, want 7", got)
	}
	if b[nlmsgHdrLen] != afInet {
		t.Errorf("family = %d, want %d", b[nlmsgHdrLen], afInet)
	}
	if b[nlmsgHdrLen+1] != ipprotoTCP {
		t.Errorf("protocol = %d, want %d", b[nlmsgHdrLen+1], ipprotoTCP)
	}
	if got := binary.LittleEndian.Uint32(b[nlmsgHdrLen+4 : nlmsgHdrLen+8]); got != ^uint32(0) {
		t.Errorf("idiag_states = %#x, want all ones", got)
	}
}

func makeDiagMsg(family, state byte, sport, dport uint16, src, dst [16]byte, uid, inode uint32) []byte {
	b := make([]byte, inetDiagMsgLen)
	b[0] = family
	b[1] = state
	binary.BigEndian.PutUint16(b[4:6], sport)
	binary.BigEndian.PutUint16(b[6:8], dport)
	copy(b[8:24], src[:])
	copy(b[24:40], dst[:])
	binary.NativeEndian.PutUint32(b[64:68], uid)
	binary.NativeEndian.PutUint32(b[68:72], inode)
	return b
}

func TestParseDiagMsgIPv4Listen(t *testing.T) {
	src := [16]byte{127, 0, 0, 1}
	got, ok := parseDiagMsg(makeDiagMsg(afInet, 10, 3000, 0, src, [16]byte{}, 0, 123456), model.TCP)
	if !ok {
		t.Fatal("parseDiagMsg returned false")
	}
	if got.Local.String() != "127.0.0.1:3000" {
		t.Errorf("local = %s, want 127.0.0.1:3000", got.Local)
	}
	if got.State != model.Listen {
		t.Errorf("state = %s, want LISTEN", got.State)
	}
	if got.Family != model.V4 {
		t.Errorf("family = %s, want v4", got.Family)
	}
	if got.Inode != 123456 {
		t.Errorf("inode = %d, want 123456 (netlink uses native byte order)", got.Inode)
	}
	if !got.UIDSet || got.UID != 0 {
		t.Errorf("uid = %d (set=%v), want 0", got.UID, got.UIDSet)
	}
}

func TestParseDiagMsgIPv6Listen(t *testing.T) {
	src := [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1} // ::1
	got, ok := parseDiagMsg(makeDiagMsg(afInet6, 10, 8080, 0, src, [16]byte{}, 1000, 55), model.TCP)
	if !ok {
		t.Fatal("parseDiagMsg returned false")
	}
	if got.Local.String() != "[::1]:8080" {
		t.Errorf("local = %s, want [::1]:8080", got.Local)
	}
	if got.Family != model.V6 {
		t.Errorf("family = %s, want v6", got.Family)
	}
	if !got.UIDSet || got.UID != 1000 {
		t.Errorf("uid = %d (set=%v), want 1000", got.UID, got.UIDSet)
	}
}

func TestParseDiagMsgUDP(t *testing.T) {
	got, ok := parseDiagMsg(makeDiagMsg(afInet, 7, 53, 0, [16]byte{}, [16]byte{}, 0, 9), model.UDP)
	if !ok {
		t.Fatal("parseDiagMsg returned false")
	}
	if got.State != model.Listen {
		t.Errorf("state = %s, want LISTEN for a bound UDP socket", got.State)
	}
	if got.Local.Port != 53 {
		t.Errorf("local port = %d, want 53", got.Local.Port)
	}
}

func TestParseDiagMsgTimeWait(t *testing.T) {
	src := [16]byte{127, 0, 0, 1}
	dst := [16]byte{127, 0, 0, 1}
	got, ok := parseDiagMsg(makeDiagMsg(afInet, 6, 3000, 40000, src, dst, 0, 0), model.TCP)
	if !ok {
		t.Fatal("parseDiagMsg returned false")
	}
	if got.State != model.TimeWait {
		t.Errorf("state = %s, want TIME_WAIT", got.State)
	}
	if got.Remote.Port != 40000 {
		t.Errorf("remote port = %d, want 40000", got.Remote.Port)
	}
	if got.Inode != 0 {
		t.Errorf("inode = %d, want 0", got.Inode)
	}
}

func TestParseDiagMsgShort(t *testing.T) {
	if _, ok := parseDiagMsg(make([]byte, 10), model.TCP); ok {
		t.Fatal("short message should not parse")
	}
}
