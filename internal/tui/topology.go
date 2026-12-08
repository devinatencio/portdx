//go:build linux || darwin

package tui

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"portdx/internal/model"
)

type topoPeer struct {
	Remote model.Addr
	Count  int
	Geo    *model.Geo
}

type topoNode struct {
	Name      string
	Hidden    bool
	PIDs      []int
	Listeners []model.Binding
	PeerMap   map[string]*topoPeer
	Peers     []topoPeer
	Conns     int
}

type topoScope struct {
	external int
	lan      int
	loopback int
}

type topoChild struct {
	listener *model.Binding
	peer     *topoPeer
}

func (m *Model) handleTopologyKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "T", "esc":
		m.topology = false
		m.topoOff = 0
		m.setStatus("table")
	case "j", "down":
		m.topoOff++
	case "k", "up":
		if m.topoOff > 0 {
			m.topoOff--
		}
	case "g", "home":
		m.topoOff = 0
	case "G", "end":
		m.topoOff = 1 << 20
	case "pgdown":
		m.topoOff += max(1, m.height-10)
	case "pgup":
		m.topoOff -= max(1, m.height-10)
		if m.topoOff < 0 {
			m.topoOff = 0
		}
	case "r":
		return m.refreshCmd()
	case "p":
		m.paused = !m.paused
		if m.paused {
			m.setStatus("paused (r refreshes once)")
		} else {
			m.setStatus("resumed")
		}
	case "?":
		m.help = true
	}
	return nil
}

func (m *Model) renderTopology(w, h int) string {
	nodes, scopes := m.buildTopology()
	body := m.topologyLines(nodes, scopes, w)
	bodyRows := h - 6
	if bodyRows < 1 {
		bodyRows = 1
	}
	maxOff := max(0, len(body)-bodyRows)
	if m.topoOff > maxOff {
		m.topoOff = maxOff
	}
	if m.topoOff < 0 {
		m.topoOff = 0
	}
	off := m.topoOff
	end := off + bodyRows
	if end > len(body) {
		end = len(body)
	}

	apps, listeners, conns, peers := topologyCounts(nodes)
	lines := make([]string, 0, h)
	lines = append(lines, m.topologyTitle(w), m.topologySummary(apps, listeners, conns, peers, w), "")
	lines = append(lines, body[off:end]...)
	for len(lines) < h-3 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator(w), m.topologyStatus(w), m.topologyFooter(w))
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) topologyTitle(w int) string {
	r := &row{}
	r.add(roleAccent, "portdx")
	r.add(roleDefault, "  ")
	r.add(roleHeader, m.opt.Title)
	r.add(roleDefault, "  ")
	r.add(roleAccent, "topology")
	if m.rdnsOn {
		r.add(roleMuted, "  (dns)")
	}
	if m.udp {
		r.add(roleMuted, "  (udp)")
	}
	if m.netReady {
		for _, withSpark := range []bool{true, false} {
			if m.addRightParts(r, m.netRateParts(withSpark), w) {
				break
			}
		}
	}
	return r.finish(m.style, w)
}

func (m *Model) topologyStatus(w int) string {
	left := m.currentStatus()
	if left == "" {
		switch {
		case m.paused:
			left = "paused"
		case m.lastRefresh.IsZero() && m.loading:
			left = "loading..."
		case m.filter != "":
			left = "filter " + strconv.Quote(m.filter)
		}
	}
	right := ""
	if !m.lastRefresh.IsZero() {
		right = "updated " + humanAge(time.Since(m.lastRefresh))
	}
	r := &row{}
	kind := roleMuted
	if isErrorStatus(left) {
		kind = roleError
	}
	r.add(kind, "  "+left)
	m.addRight(r, right, w)
	return r.finish(m.style, w)
}

func (m *Model) topologySummary(apps, listeners, conns, peers, w int) string {
	line := fmt.Sprintf("%d apps · %d listeners · %d connections · %d peers", apps, listeners, conns, peers)
	return m.style.paint(roleMuted, pad("  "+line, w))
}

func (m *Model) topologyFooter(w int) string {
	line := "j/k scroll · T/esc back · r refresh · p pause · ? help · q quit"
	return m.style.paint(roleMuted, pad(line, w))
}

func topologyCounts(nodes []topoNode) (apps, listeners, conns, peers int) {
	apps = len(nodes)
	for _, n := range nodes {
		listeners += len(n.Listeners)
		conns += n.Conns
		peers += len(n.Peers)
	}
	return apps, listeners, conns, peers
}

func (m *Model) buildTopology() ([]topoNode, map[serviceKey]topoScope) {
	scopes := make(map[serviceKey]topoScope)
	for _, b := range m.connections {
		if b.Socket.Remote.Port == 0 || b.Socket.State == model.TimeWait || b.Socket.State == model.Close {
			continue
		}
		key := serviceKey{proto: b.Socket.Proto, port: b.Socket.Local.Port}
		s := scopes[key]
		switch classifyRemote(b.Socket.Remote) {
		case remoteExternal:
			s.external++
		case remoteLAN:
			s.lan++
		case remoteLoopback:
			s.loopback++
		}
		scopes[key] = s
	}

	nodes := make(map[string]*topoNode)
	get := func(b model.Binding) *topoNode {
		name, hidden := topoName(b)
		n := nodes[name]
		if n == nil {
			n = &topoNode{Name: name, Hidden: hidden, PeerMap: make(map[string]*topoPeer)}
			nodes[name] = n
		}
		for _, p := range b.Processes {
			if !slices.Contains(n.PIDs, p.PID) {
				n.PIDs = append(n.PIDs, p.PID)
			}
		}
		sort.Ints(n.PIDs)
		return n
	}

	for _, b := range m.listeners {
		n := get(b)
		n.Listeners = append(n.Listeners, b)
	}

	for _, b := range m.connections {
		if b.Socket.Remote.Port == 0 || b.Socket.State == model.TimeWait || b.Socket.State == model.Close {
			continue
		}
		n := get(b)
		n.Conns++
		key := b.Socket.Remote.String()
		p := n.PeerMap[key]
		if p == nil {
			p = &topoPeer{Remote: b.Socket.Remote, Geo: b.Geo}
			n.PeerMap[key] = p
		}
		p.Count++
		if p.Geo == nil {
			p.Geo = b.Geo
		}
	}

	out := make([]topoNode, 0, len(nodes))
	for _, n := range nodes {
		for _, p := range n.PeerMap {
			n.Peers = append(n.Peers, *p)
		}
		sort.SliceStable(n.Listeners, func(i, j int) bool {
			if n.Listeners[i].Socket.Local.Port != n.Listeners[j].Socket.Local.Port {
				return n.Listeners[i].Socket.Local.Port < n.Listeners[j].Socket.Local.Port
			}
			return n.Listeners[i].Socket.Proto < n.Listeners[j].Socket.Proto
		})
		sort.SliceStable(n.Peers, func(i, j int) bool {
			if n.Peers[i].Count != n.Peers[j].Count {
				return n.Peers[i].Count > n.Peers[j].Count
			}
			return n.Peers[i].Remote.String() < n.Peers[j].Remote.String()
		})
		out = append(out, *n)
	}

	sort.SliceStable(out, func(i, j int) bool {
		// Listener-owning apps first, then client-only apps.
		li := len(out[i].Listeners) > 0
		lj := len(out[j].Listeners) > 0
		if li != lj {
			return li
		}
		si := len(out[i].Listeners)*3 + len(out[i].Peers) + out[i].Conns
		sj := len(out[j].Listeners)*3 + len(out[j].Peers) + out[j].Conns
		if si != sj {
			return si > sj
		}
		return out[i].Name < out[j].Name
	})
	return out, scopes
}

func topoName(b model.Binding) (string, bool) {
	if len(b.Processes) > 0 {
		name := b.Processes[0].DisplayName()
		if name == "" {
			name = b.Processes[0].Cmd
		}
		if name != "" {
			return name, false
		}
	}
	if b.Hidden {
		if b.HiddenUser != "" {
			return "<hidden: " + b.HiddenUser + ">", true
		}
		return "<hidden>", true
	}
	return "<no owner>", false
}

func (m *Model) topologyLines(nodes []topoNode, scopes map[serviceKey]topoScope, w int) []string {
	lines := make([]string, 0, len(nodes)*3)
	for i, n := range nodes {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.topologyNodeLine(n, w))

		children := make([]topoChild, 0, len(n.Listeners)+len(n.Peers))
		for j := range n.Listeners {
			children = append(children, topoChild{listener: &n.Listeners[j]})
		}
		for j := range n.Peers {
			children = append(children, topoChild{peer: &n.Peers[j]})
		}
		for j, child := range children {
			prefix := "  ├─ "
			if j == len(children)-1 {
				prefix = "  └─ "
			}
			if child.listener != nil {
				lines = append(lines, m.topologyListenerLine(prefix, *child.listener, scopes, w))
			} else if child.peer != nil {
				lines = append(lines, m.topologyPeerLine(prefix, *child.peer, w))
			}
		}
	}
	if len(lines) == 0 {
		return []string{"  no active sockets"}
	}
	return lines
}

func (m *Model) topologyNodeLine(n topoNode, w int) string {
	marker, role := "● ", roleListen
	if n.Hidden {
		marker, role = "○ ", roleError
	}
	nameW := min(30, max(10, w-32))
	r := &row{}
	r.add(role, marker)
	addCol(r, roleHeader, n.Name, nameW)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, topoPIDs(n.PIDs), 14)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, fmt.Sprintf("%d conns", n.Conns), 9)
	return r.finish(m.style, w)
}

func topoPIDs(pids []int) string {
	switch len(pids) {
	case 0:
		return ""
	case 1:
		return "pid " + strconv.Itoa(pids[0])
	default:
		parts := make([]string, 0, len(pids))
		for _, pid := range pids {
			parts = append(parts, strconv.Itoa(pid))
		}
		return "pids " + strings.Join(parts, ",")
	}
}

func (m *Model) topologyListenerLine(prefix string, b model.Binding, scopes map[serviceKey]topoScope, w int) string {
	r := &row{}
	r.add(roleMuted, prefix)
	addCol(r, roleConn, fmt.Sprintf(":%d", b.Socket.Local.Port), 8)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, b.Socket.Proto.String(), 5)
	r.add(roleDefault, " ")
	addCol(r, roleListen, "LISTEN", 8)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, fmt.Sprintf("%d conns", b.Conns), 9)

	note := topoScopeText(scopes[serviceKey{proto: b.Socket.Proto, port: b.Socket.Local.Port}])
	if note != "" {
		if budget := w - r.width() - 1; budget > 0 {
			r.add(roleDefault, " ")
			r.add(roleNote, truncate(note, budget))
		}
	}
	return r.finish(m.style, w)
}

func topoScopeText(s topoScope) string {
	parts := make([]string, 0, 3)
	if s.external > 0 {
		parts = append(parts, fmt.Sprintf("external %d", s.external))
	}
	if s.lan > 0 {
		parts = append(parts, fmt.Sprintf("LAN %d", s.lan))
	}
	if s.loopback > 0 {
		parts = append(parts, fmt.Sprintf("loopback %d", s.loopback))
	}
	return strings.Join(parts, " · ")
}

func (m *Model) topologyPeerLine(prefix string, p topoPeer, w int) string {
	remoteW := 30
	if w < 100 {
		remoteW = 24
	}
	geoW := w - (5 + 2 + remoteW + 1 + 6 + 1)
	if geoW < 8 {
		geoW = 0
		remoteW = max(10, w-(5+2+1+6+1))
	}
	geo := ""
	if p.Geo != nil {
		geo = p.Geo.Short()
	}

	r := &row{}
	r.add(roleMuted, prefix)
	r.add(roleConn, "→ ")
	addCol(r, roleConn, p.Remote.String(), remoteW)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, fmt.Sprintf("×%d", p.Count), 6)
	if geoW > 0 {
		r.add(roleDefault, " ")
		addCol(r, roleTx, geo, geoW)
	}
	return r.finish(m.style, w)
}
