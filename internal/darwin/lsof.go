package darwin

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"

	"portdx/internal/model"
)

// Bindings uses lsof as the pragmatic macOS backend. It is intentionally
// isolated behind the same model.Binding type as the native Linux backend so
// it can be replaced with a sysctl/libproc implementation later.
func Bindings(ctx context.Context, opt model.Options) ([]model.Binding, error) {
	args := []string{"-nP", "-FpcunLtPTi", "-iTCP"}
	if opt.UDP {
		args = append(args, "-iUDP")
	}
	out, err := exec.CommandContext(ctx, lsofPath(), args...).Output()
	if err != nil {
		// lsof exits 1 when nothing matches.
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
			return nil, nil
		}
		return nil, fmt.Errorf("lsof: %w", err)
	}
	return parseLsof(out)
}

func lsofPath() string {
	if p, err := exec.LookPath("lsof"); err == nil {
		return p
	}
	return "/usr/sbin/lsof"
}

type rawBinding struct {
	pid   int
	cmd   string
	login string
	uid   uint32
	sock  model.Socket
}

type lsofFile struct {
	typ   string
	proto string
	name  string
	state model.State
	inode uint64
	valid bool
}

func parseLsof(data []byte) ([]model.Binding, error) {
	var (
		raw     []rawBinding
		pid     int
		cmdName string
		login   string
		uid     uint32
		cur     lsofFile
		flush   func()
	)

	flush = func() {
		if pid != 0 && cur.valid && cur.name != "" && cur.proto != "" {
			family := model.V4
			if strings.EqualFold(cur.typ, "IPv6") {
				family = model.V6
			}
			proto := model.TCP
			if strings.EqualFold(cur.proto, "UDP") {
				proto = model.UDP
			}
			local, remote := parseLsofName(cur.name, family)
			state := resolveState(proto, cur.state, remote)
			raw = append(raw, rawBinding{
				pid:   pid,
				cmd:   cmdName,
				login: login,
				uid:   uid,
				sock: model.Socket{
					Proto:  proto,
					Family: family,
					Local:  local,
					Remote: remote,
					State:  state,
					Inode:  cur.inode,
				},
			})
		}
		cur = lsofFile{}
	}

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		tag, val := line[0], line[1:]
		switch tag {
		case 'p':
			flush()
			pid, _ = strconv.Atoi(val)
			cmdName, login = "", ""
			uid = 0
		case 'c':
			cmdName = val
		case 'u':
			v, _ := strconv.ParseUint(val, 10, 32)
			uid = uint32(v)
		case 'L':
			login = val
		case 'f':
			flush()
			cur.valid = true
		case 't':
			cur.typ = val
		case 'P':
			cur.proto = val
		case 'i':
			cur.inode, _ = strconv.ParseUint(val, 10, 64)
		case 'T':
			if strings.HasPrefix(val, "ST=") {
				cur.state = mapState(strings.TrimPrefix(val, "ST="))
			}
		case 'n':
			cur.name = val
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return nil, err
	}

	// lsof can report the same socket through duplicate fds; collapse those.
	seen := make(map[string]bool)
	uniq := raw[:0]
	for _, r := range raw {
		key := fmt.Sprintf("%d|%s|%s|%s|%s", r.pid, r.sock.Proto, r.sock.Local, r.sock.Remote, r.sock.State)
		if seen[key] {
			continue
		}
		seen[key] = true
		uniq = append(uniq, r)
	}

	var pids []int
	pidSeen := make(map[int]bool)
	for _, r := range uniq {
		if !pidSeen[r.pid] {
			pidSeen[r.pid] = true
			pids = append(pids, r.pid)
		}
	}
	procs, err := readProcesses(pids)
	if err != nil {
		procs = map[int]model.Process{} // fall back to lsof's own fields
	}

	out := make([]model.Binding, 0, len(uniq))
	for _, r := range uniq {
		p, ok := procs[r.pid]
		if !ok {
			user := r.login
			if user == "" {
				user = strconv.FormatUint(uint64(r.uid), 10)
			}
			p = model.Process{PID: r.pid, UID: r.uid, User: user, Cmd: r.cmd}
		}
		out = append(out, model.Binding{Socket: r.sock, Processes: []model.Process{p}})
	}
	return out, nil
}

// resolveState derives a useful state for UDP, which has no TCP state machine.
// A UDP socket with a remote endpoint is a connected flow; a bound socket with
// no remote is the UDP equivalent of LISTEN.
func resolveState(proto model.Proto, state model.State, remote model.Addr) model.State {
	if proto == model.UDP {
		if remote.Port != 0 {
			return model.Established
		}
		return model.Listen
	}
	if state != "" {
		return state
	}
	return model.Unknown
}

func mapState(s string) model.State {
	switch strings.ToUpper(s) {
	case "LISTEN":
		return model.Listen
	case "ESTABLISHED":
		return model.Established
	case "TIME_WAIT":
		return model.TimeWait
	case "CLOSE_WAIT":
		return model.CloseWait
	case "SYN_SENT":
		return model.SynSent
	case "SYN_RECV":
		return model.SynRecv
	case "FIN_WAIT1":
		return model.FinWait1
	case "FIN_WAIT2":
		return model.FinWait2
	case "LAST_ACK":
		return model.LastAck
	case "CLOSING":
		return model.Closing
	case "CLOSED":
		return model.Close
	case "IDLE":
		return model.Established
	}
	return model.Unknown
}

func parseLsofName(name string, family model.Family) (model.Addr, model.Addr) {
	loc, rem, hasRemote := strings.Cut(name, "->")
	local := parseOneAddr(loc, family)
	if !hasRemote {
		return local, model.Addr{}
	}
	return local, parseOneAddr(rem, family)
}

func parseOneAddr(s string, family model.Family) model.Addr {
	s = strings.TrimSpace(s)
	unspecified := netip.IPv4Unspecified()
	if family == model.V6 {
		unspecified = netip.IPv6Unspecified()
	}
	if s == "" {
		return model.Addr{IP: unspecified}
	}

	host, portStr := s, "0"
	if strings.HasPrefix(s, "[") {
		if idx := strings.LastIndex(s, "]:"); idx >= 0 {
			host, portStr = s[1:idx], s[idx+2:]
		} else {
			host = strings.Trim(s, "[]")
		}
	} else if idx := strings.LastIndexByte(s, ':'); idx >= 0 {
		host, portStr = s[:idx], s[idx+1:]
	}

	var port uint16
	if portStr != "*" && portStr != "" {
		if v, err := strconv.ParseUint(portStr, 10, 16); err == nil {
			port = uint16(v)
		}
	}

	addr := model.Addr{IP: unspecified, Port: port}
	if host != "" && host != "*" {
		if ip, err := netip.ParseAddr(host); err == nil {
			addr.IP = ip
		}
	}
	return addr
}
