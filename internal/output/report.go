package output

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"portdx/internal/model"
	"portdx/internal/service"
)

type reportKey struct {
	proto model.Proto
	port  uint16
}

type reportScope struct {
	external int
	lan      int
	loopback int
}

type reportPeer struct {
	remote  model.Addr
	host    string
	service string
	conns   int
	apps    []string
}

func writeReport(w io.Writer, bindings []model.Binding, opt Options) {
	listeners := make([]model.Binding, 0)
	connections := make([]model.Binding, 0)
	for _, b := range bindings {
		if b.Socket.State == model.Listen {
			listeners = append(listeners, b)
		} else {
			connections = append(connections, b)
		}
	}

	scopes := reportScopes(connections)
	peers := reportExternalPeers(connections)
	title := opt.ReportTitle
	if title == "" {
		title = "all ports"
	}

	fmt.Fprintf(w, "%s  %s  %s\n",
		style(opt.Color, rolePort, "portdx"),
		style(opt.Color, roleHeader, title),
		style(opt.Color, roleDim, "report"))
	summary := fmt.Sprintf(
		"%d %s · %d %s · %d %s",
		len(listeners), reportNoun(len(listeners), "listener", "listeners"),
		len(connections), reportNoun(len(connections), "connection", "connections"),
		len(peers), reportNoun(len(peers), "external peer", "external peers"))
	if opt.WatchInterval > 0 {
		summary += " · watch " + opt.WatchInterval.String()
	}
	fmt.Fprintln(w, style(opt.Color, roleDim, summary))

	if len(listeners) == 0 && len(connections) == 0 {
		fmt.Fprintln(w, style(opt.Color, roleDim, "no matching sockets"))
		return
	}

	writeReportListeners(w, listeners, scopes, opt.Color)
	if len(connections) > 0 {
		writeReportConnections(w, connections, opt.Color)
	}
	if len(peers) > 0 {
		writeReportPeers(w, peers, opt.Color)
	}
}

func reportSection(w io.Writer, name string, count int, color bool) {
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%s  %s\n",
		style(color, roleHeader, name),
		style(color, roleDim, fmt.Sprintf("(%d)", count)))
}

func writeReportListeners(w io.Writer, listeners []model.Binding, scopes map[reportKey]reportScope, color bool) {
	reportSection(w, "LISTENERS", len(listeners), color)
	if len(listeners) == 0 {
		fmt.Fprintln(w, style(color, roleDim, "  none"))
		return
	}

	for _, b := range listeners {
		writeReportRow(w, reportListenerCells(b, scopes), []int{3, 8, 5, 28, 9, 10, 0}, color)
	}
}

func reportListenerCells(b model.Binding, scopes map[reportKey]reportScope) []tableCell {
	dotRole := roleListen
	noteRole := roleDim
	if b.Hidden || b.Hint != "" || b.Shared {
		dotRole = roleWarning
		noteRole = roleWarning
	}

	user := "-"
	userRole := roleDim
	if len(b.Processes) > 0 {
		user = b.Processes[0].User
		if user == "" {
			user = "-"
		}
		userRole = roleDefault
	} else if b.Hidden {
		user = b.HiddenUser
		if user == "" {
			user = "?"
		}
		userRole = roleWarning
	}

	proc := reportProcess(b, 28)
	procRole := roleDefault
	if len(b.Processes) == 0 {
		procRole = roleDim
	}

	conns := reportConnCount(b.Conns)
	connRole := roleDefault
	if b.Conns == 0 {
		connRole = roleDim
	}

	note := reportListenerNote(b, scopes[reportKey{b.Socket.Proto, b.Socket.Local.Port}])
	return []tableCell{
		{"  ●", dotRole},
		{":" + strconv.Itoa(int(b.Socket.Local.Port)), rolePort},
		{b.Socket.Proto.String(), roleDim},
		{proc, procRole},
		{user, userRole},
		{conns, connRole},
		{note, noteRole},
	}
}

func writeReportConnections(w io.Writer, connections []model.Binding, color bool) {
	reportSection(w, "CONNECTIONS", len(connections), color)
	for _, b := range connections {
		writeReportRow(w, reportConnectionCells(b), []int{3, 8, 5, 12, 30, 0}, color)
	}
}

func reportConnectionCells(b model.Binding) []tableCell {
	stateRole := stateColorRole(b.Socket.State)
	proc := reportProcess(b, 24)
	procRole := roleDefault
	if len(b.Processes) == 0 {
		procRole = roleDim
	}
	return []tableCell{
		{"  ●", stateRole},
		{":" + strconv.Itoa(int(b.Socket.Local.Port)), rolePort},
		{b.Socket.Proto.String(), roleDim},
		{string(b.Socket.State), stateRole},
		{b.Socket.Remote.String(), remoteColorRole(b.Socket.Remote)},
		{proc, procRole},
	}
}

func writeReportPeers(w io.Writer, peers []reportPeer, color bool) {
	reportSection(w, "EXTERNAL PEERS", len(peers), color)
	showHost := false
	for _, p := range peers {
		if p.host != "" {
			showHost = true
			break
		}
	}
	for _, p := range peers {
		cells, widths := reportPeerCells(p, showHost)
		writeReportRow(w, cells, widths, color)
	}
}

func reportPeerCells(p reportPeer, showHost bool) ([]tableCell, []int) {
	svc := p.service
	if svc == "" {
		svc = "-"
	}
	apps := strings.Join(p.apps, ", ")
	if apps == "" {
		apps = "-"
	}
	cells := []tableCell{
		{"  ↗", roleExternal},
		{p.remote.String(), roleExternal},
		{svc, roleDim},
		{reportConnCount(p.conns), roleDefault},
		{apps, roleDefault},
	}
	widths := []int{3, 30, 9, 10, 20, 0}
	if showHost {
		cells = append(cells, tableCell{shortHost(p.host, 48), roleDim})
	} else {
		widths = []int{3, 30, 9, 10, 0}
	}
	return cells, widths
}

func reportScopes(connections []model.Binding) map[reportKey]reportScope {
	out := make(map[reportKey]reportScope)
	for _, b := range connections {
		key := reportKey{b.Socket.Proto, b.Socket.Local.Port}
		s := out[key]
		switch classifyRemote(b.Socket.Remote) {
		case remoteExternal:
			s.external++
		case remoteLAN:
			s.lan++
		case remoteLoopback:
			s.loopback++
		}
		out[key] = s
	}
	return out
}

func reportExternalPeers(connections []model.Binding) []reportPeer {
	byRemote := make(map[string]*reportPeer)
	for _, b := range connections {
		if classifyRemote(b.Socket.Remote) != remoteExternal {
			continue
		}
		key := b.Socket.Remote.String()
		p := byRemote[key]
		if p == nil {
			p = &reportPeer{
				remote:  b.Socket.Remote,
				host:    b.RemoteHost,
				service: service.Name(b.Socket.Remote.Port),
			}
			byRemote[key] = p
		}
		p.conns++
		if p.host == "" {
			p.host = b.RemoteHost
		}
		for _, proc := range b.Processes {
			p.addApp(proc.DisplayName())
		}
	}

	peers := make([]reportPeer, 0, len(byRemote))
	for _, p := range byRemote {
		sort.Strings(p.apps)
		peers = append(peers, *p)
	}
	sort.SliceStable(peers, func(i, j int) bool {
		if peers[i].conns != peers[j].conns {
			return peers[i].conns > peers[j].conns
		}
		return peers[i].remote.String() < peers[j].remote.String()
	})
	return peers
}

func (p *reportPeer) addApp(name string) {
	if name == "" {
		return
	}
	for _, app := range p.apps {
		if app == name {
			return
		}
	}
	p.apps = append(p.apps, name)
}

func reportListenerNote(b model.Binding, scope reportScope) string {
	parts := make([]string, 0, 4)
	if scope.external > 0 {
		parts = append(parts, fmt.Sprintf("external %d", scope.external))
	}
	if scope.lan > 0 {
		parts = append(parts, fmt.Sprintf("LAN %d", scope.lan))
	}
	if scope.loopback > 0 {
		parts = append(parts, fmt.Sprintf("loopback %d", scope.loopback))
	}
	parts = append(parts, notesFor(b)...)
	return strings.Join(parts, " · ")
}

func reportProcess(b model.Binding, width int) string {
	if len(b.Processes) == 0 {
		if b.Hidden {
			return "<hidden>"
		}
		return "-"
	}
	name := b.Processes[0].DisplayName()
	if name == "" {
		name = b.Processes[0].Cmd
	}
	if len(b.Processes) > 1 {
		name += fmt.Sprintf(" (+%d)", len(b.Processes)-1)
	}
	return shortCmd(name, width)
}

func reportConnCount(n int) string {
	if n == 1 {
		return "1 conn"
	}
	return fmt.Sprintf("%d conns", n)
}

func reportNoun(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func writeReportRow(w io.Writer, cells []tableCell, widths []int, color bool) {
	fmt.Fprint(w, formatReportRow(cells, widths, color))
	fmt.Fprintln(w)
}

func formatReportRow(cells []tableCell, widths []int, color bool) string {
	var b strings.Builder
	for i, cell := range cells {
		text := cell.text
		if i < len(widths) && widths[i] > 0 {
			text = padReportText(truncateReportText(text, widths[i]), widths[i])
		}
		if i < len(cells)-1 {
			text += "  "
		}
		b.WriteString(style(color, cell.role, text))
	}
	return b.String()
}

func truncateReportText(s string, n int) string {
	if n <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 3 {
		return string(r[:n])
	}
	return string(r[:n-3]) + "..."
}

func padReportText(s string, n int) string {
	if n <= 0 {
		return s
	}
	if width := utf8.RuneCountInString(s); width < n {
		return s + strings.Repeat(" ", n-width)
	}
	return s
}
