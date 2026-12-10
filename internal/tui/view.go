//go:build linux || darwin

package tui

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"

	"portdx/internal/model"
	"portdx/internal/nettop"
	"portdx/internal/output"
)

type role uint8

const (
	roleDefault role = iota
	roleHeader
	roleMuted
	roleAccent
	roleListen
	roleConn
	roleRx
	roleTx
	roleNote
	roleError
	roleSelected
)

const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiReverse = "\x1b[7m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiMagenta = "\x1b[35m"
	ansiCyan    = "\x1b[36m"
)

type theme struct {
	color bool
}

func (t theme) paint(r role, s string) string {
	if !t.color || s == "" {
		return s
	}
	switch r {
	case roleHeader:
		return ansiBold + s + ansiReset
	case roleMuted:
		return ansiDim + s + ansiReset
	case roleAccent:
		return ansiBold + ansiCyan + s + ansiReset
	case roleListen:
		return ansiGreen + s + ansiReset
	case roleConn:
		return ansiCyan + s + ansiReset
	case roleRx:
		return ansiBold + ansiCyan + s + ansiReset
	case roleTx:
		return ansiBold + ansiMagenta + s + ansiReset
	case roleNote:
		return ansiYellow + s + ansiReset
	case roleError:
		return ansiRed + s + ansiReset
	case roleSelected:
		return ansiReverse + s + ansiReset
	default:
		return s
	}
}

type segment struct {
	kind role
	text string
}

type row struct {
	segs []segment
}

func (r *row) add(kind role, s string) {
	if s == "" {
		return
	}
	if n := len(r.segs); n > 0 && r.segs[n-1].kind == kind {
		r.segs[n-1].text += s
		return
	}
	r.segs = append(r.segs, segment{kind: kind, text: s})
}

func (r *row) width() int {
	n := 0
	for _, s := range r.segs {
		n += textWidth(s.text)
	}
	return n
}

func (r *row) padTo(w int) {
	if n := w - r.width(); n > 0 {
		r.add(roleDefault, strings.Repeat(" ", n))
	}
}

func (r *row) render(t theme) string {
	var b strings.Builder
	for _, s := range r.segs {
		b.WriteString(t.paint(s.kind, s.text))
	}
	return b.String()
}

func (r *row) finish(t theme, w int) string {
	r.padTo(w)
	return r.render(t)
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "portdx"
	return v
}

func (m *Model) render() string {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	m.width, m.height = w, h

	if w < 72 || h < 8 {
		return truncate("terminal too small (need at least 72x8)", w)
	}
	if m.details {
		return m.renderDetailsOverlay(w, h)
	}
	return m.renderBase(w, h)
}

func (m *Model) renderBase(w, h int) string {
	if m.help {
		return m.renderHelp(w, h)
	}
	if m.bandwidth {
		return m.renderBandwidth(w, h)
	}
	if m.summary {
		return m.renderSummary(w, h)
	}
	if m.topology {
		return m.renderTopology(w, h)
	}
	if m.twoPane() {
		if m.zoom {
			return m.renderTable(w, h)
		}
		return m.renderTwoPane(w, h)
	}
	if m.activePane() == paneConnections && w < 80 {
		return truncate("widen terminal for connections view (80+ columns)", w)
	}
	return m.renderTable(w, h)
}

// renderTable draws the single-pane fallback (listeners or connections).
func (m *Model) renderTable(w, h int) string {
	connections := m.activePane() == paneConnections
	rows := m.activeRows()

	lines := make([]string, 0, h)
	lines = append(lines, m.headerLine(w, connections), m.separator(w), m.columnHeader(w, connections))

	start := m.activeOff()
	end := start + m.rows()
	if end > len(rows) {
		end = len(rows)
	}
	for i := start; i < end; i++ {
		lines = append(lines, m.rowLine(i, rows[i], w, connections))
	}
	if len(rows) == 0 {
		msg := "  no listeners match"
		if connections {
			msg = "  no connections match"
		}
		if m.lastRefresh.IsZero() && m.loading {
			msg = "  loading..."
		}
		lines = append(lines, m.style.paint(roleMuted, pad(msg, w)))
	}
	for len(lines) < h-3 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator(w), m.statusLine(w), m.footerLine(w, connections))
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) headerLine(w int, connections bool) string {
	r := &row{}
	r.add(roleAccent, "portdx")
	r.add(roleDefault, "  ")
	r.add(roleHeader, m.opt.Title)
	r.add(roleDefault, "  ")

	mode := "listeners"
	noun := "listener(s)"
	if connections {
		mode = "connections"
		noun = "connection(s)"
	}
	if m.allConns {
		mode = "all connections"
	}
	if m.outboundOnly {
		mode = "outbound"
	}
	if connections && m.zoom {
		if sel := m.selectedListenerBinding(); sel != nil {
			mode = fmt.Sprintf("connections :%d", sel.Socket.Local.Port)
		}
	}
	r.add(roleAccent, mode)
	if m.zoom {
		r.add(roleMuted, " (zoom)")
	}
	if m.appScope && m.twoPane() {
		r.add(roleMuted, " (app)")
	}
	if m.rdnsOn {
		r.add(roleMuted, " (dns)")
	}
	if m.udp {
		r.add(roleMuted, " (udp)")
	}

	count := fmt.Sprintf("%d %s", len(m.activeRows()), noun)
	if m.netReady && w >= 110 {
		prefix := []rowPart{{text: count, role: roleMuted}, {text: " · ", role: roleMuted}}
		for _, withSpark := range []bool{true, false} {
			parts := append([]rowPart{}, prefix...)
			parts = append(parts, m.netRateParts(withSpark)...)
			if m.addRightParts(r, parts, w) {
				return r.finish(m.style, w)
			}
		}
	}
	m.addRight(r, count, w)
	return r.finish(m.style, w)
}

func (m *Model) addRight(r *row, right string, width int) {
	available := width - r.width()
	if available <= 1 {
		return
	}
	right = truncate(right, available-1)
	if right == "" {
		return
	}
	gap := available - textWidth(right)
	if gap < 1 {
		gap = 1
	}
	r.add(roleDefault, strings.Repeat(" ", gap))
	r.add(roleMuted, right)
}

type rowPart struct {
	text string
	role role
}

func (m *Model) addRightParts(r *row, parts []rowPart, width int) bool {
	total := 0
	for _, part := range parts {
		total += textWidth(part.text)
	}
	available := width - r.width()
	if total+1 > available {
		return false
	}
	gap := available - total
	if gap < 1 {
		gap = 1
	}
	r.add(roleDefault, strings.Repeat(" ", gap))
	for _, part := range parts {
		r.add(part.role, part.text)
	}
	return true
}

func (m *Model) netRateParts(withSpark bool) []rowPart {
	parts := []rowPart{
		{text: "host ", role: roleMuted},
		{text: "↓ ", role: roleRx},
		{text: formatBitRate(m.netRX), role: roleRx},
	}
	if withSpark && len(m.netRXHist) >= 3 {
		parts = append(parts, rowPart{text: " " + sparkline(m.netRXHist, netHistorySamples), role: roleRx})
	}
	parts = append(parts,
		rowPart{text: "  ↑ ", role: roleTx},
		rowPart{text: formatBitRate(m.netTX), role: roleTx},
	)
	if withSpark && len(m.netTXHist) >= 3 {
		parts = append(parts, rowPart{text: " " + sparkline(m.netTXHist, netHistorySamples), role: roleTx})
	}
	return parts
}

func sparkline(values []float64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(values) > width {
		values = values[len(values)-width:]
	}
	max := 0.0
	for _, value := range values {
		if value > max {
			max = value
		}
	}
	if max <= 0 {
		return strings.Repeat(" ", width)
	}
	scale := max * 1.05
	levels := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for i := len(values); i < width; i++ {
		b.WriteByte(' ')
	}
	for _, value := range values {
		level := int(value/scale*float64(len(levels)-1) + 0.5)
		if level < 0 {
			level = 0
		}
		if level >= len(levels) {
			level = len(levels) - 1
		}
		b.WriteRune(levels[level])
	}
	return b.String()
}

func (m *Model) separator(w int) string {
	if w < 1 {
		return ""
	}
	return m.style.paint(roleMuted, strings.Repeat("─", w))
}

type tableLayout struct {
	procWidth    int
	localWidth   int
	remoteWidth  int
	addressWidth int
	showUser     bool
	showAge      bool
	showSeen     bool
	showNotes    bool
	connections  bool
}

func notesReserve(width int, show bool) int {
	if !show {
		return 0
	}
	switch {
	case width >= 220:
		return 32
	case width >= 180:
		return 26
	default:
		return 18
	}
}

func layoutFor(width int, connections bool) tableLayout {
	return layoutForWidths(width, connections, 0, 0)
}

func (m *Model) tableLayout(width int, connections bool) tableLayout {
	if !connections {
		return layoutFor(width, connections)
	}
	local, remote := m.maxAddressWidths()
	return layoutForWidths(width, connections, local, remote)
}

func (m *Model) maxAddressWidths() (local, remote int) {
	for _, b := range m.activeRows() {
		if w := textWidth(b.Socket.Local.String()); w > local {
			local = w
		}
		if b.Socket.Remote.Port != 0 {
			if w := textWidth(m.remoteDisplay(b.Socket.Remote, 0)); w > remote {
				remote = w
			}
		}
	}
	if local > 47 {
		local = 47
	}
	if remote > 47 {
		remote = 47
	}
	return local, remote
}

func layoutForWidths(width int, connections bool, maxLocal, maxRemote int) tableLayout {
	l := tableLayout{connections: connections}

	if connections {
		// marker(2) + port(6) + proto(5) + state(12) + pid(7) plus
		// separators. LOCAL and REMOTE are sized to the visible data, capped
		// at the longest IPv6 addr:port, so IPv4 views leave more room for
		// the process and notes columns.
		l.showUser = width >= 115
		l.showSeen = width >= 100
		l.showNotes = width >= 150
		fixed := 38
		if l.showUser {
			fixed += 10
		}
		if l.showSeen {
			fixed += 7
		}
		fixed += notesReserve(width, l.showNotes)
		procMin := 6
		if width >= 100 {
			procMin = 12
		}
		if width >= 140 {
			procMin = 14
		}
		addrBudget := width - fixed - procMin
		if addrBudget > 94 {
			addrBudget = 94 // two maximum-length IPv6 addr:port strings
		}
		if addrBudget < 36 {
			addrBudget = 36
		}

		localW, remoteW := maxLocal, maxRemote
		if localW <= 0 || remoteW <= 0 {
			localW = addrBudget / 2
			remoteW = addrBudget - localW
		}
		if total := localW + remoteW; total > addrBudget {
			localW = addrBudget * localW / total
			remoteW = addrBudget - localW
		}
		if localW < 6 {
			localW = 6
		}
		if remoteW < 6 {
			remoteW = 6
		}
		l.localWidth = localW
		l.remoteWidth = remoteW
		l.procWidth = width - fixed - localW - remoteW
	} else {
		// marker(2) + port(6) + proto(5) + state(12) + pid(7) + CONNS(6)
		// plus separators.
		l.showUser = width >= 100
		l.showAge = width >= 115
		l.showNotes = width >= 140
		fixed := 44
		if l.showUser {
			fixed += 10
		}
		if l.showAge {
			fixed += 8
		}
		fixed += notesReserve(width, l.showNotes)
		procMin := 8
		if width >= 100 {
			procMin = 14
		}
		addrBudget := width - fixed - procMin
		if addrBudget > 47 {
			addrBudget = 47 // maximum-length IPv6 addr:port
		}
		if addrBudget < 22 {
			addrBudget = 22
		}
		l.addressWidth = addrBudget
		l.procWidth = width - fixed - addrBudget
	}

	if l.procWidth > 40 {
		l.procWidth = 40
	}
	if l.procWidth < 6 {
		l.procWidth = 6
	}
	return l
}

func addCol(r *row, kind role, s string, width int) {
	r.add(kind, pad(s, width))
}

func addColRight(r *row, kind role, s string, width int) {
	r.add(kind, padLeft(s, width))
}

func (m *Model) columnHeader(w int, connections bool) string {
	l := m.tableLayout(w, connections)

	r := &row{}
	r.add(roleHeader, "  ")
	addCol(r, roleHeader, "PORT", 6)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "PROTO", 5)
	r.add(roleDefault, " ")
	if connections {
		addCol(r, roleHeader, "LOCAL", l.localWidth)
		r.add(roleDefault, " ")
		addCol(r, roleHeader, "REMOTE", l.remoteWidth)
	} else {
		addCol(r, roleHeader, "ADDRESS", l.addressWidth)
	}
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "STATE", 12)
	r.add(roleDefault, " ")
	if connections && l.showSeen {
		addColRight(r, roleHeader, "SEEN", 6)
		r.add(roleDefault, " ")
	}
	addCol(r, roleHeader, "PID", 7)
	r.add(roleDefault, " ")
	if l.showUser {
		addCol(r, roleHeader, "USER", 9)
		r.add(roleDefault, " ")
	}
	addCol(r, roleHeader, "PROCESS", l.procWidth)
	if !connections {
		if l.showAge {
			r.add(roleDefault, " ")
			addColRight(r, roleHeader, "AGE", 7)
		}
		r.add(roleDefault, " ")
		addColRight(r, roleHeader, "CONNS", 6)
	}
	if l.showNotes {
		r.add(roleDefault, " ")
		addCol(r, roleHeader, "NOTES", 5)
	}
	return r.finish(m.style, w)
}

func (m *Model) rowLine(i int, b model.Binding, w int, connections bool) string {
	l := m.tableLayout(w, connections)

	marker := " "
	if i == m.activeSel() {
		marker = ">"
	}

	pid, user, cmd, age := "-", "-", "-", "-"
	if len(b.Processes) > 0 {
		p := b.Processes[0]
		pid = strconv.Itoa(p.PID)
		user = p.User
		if user == "" {
			user = "-"
		}
		if len(b.Processes) > 1 {
			cmd = fmt.Sprintf("%s (+%d)", p.DisplayName(), len(b.Processes)-1)
		} else {
			cmd = p.DisplayName()
		}
		if !p.Start.IsZero() {
			age = humanAge(time.Since(p.Start))
		}
	} else if b.Hidden {
		user = "?"
		cmd = "<hidden>"
		age = "?"
		if b.HiddenUser != "" {
			user = b.HiddenUser
		}
		if b.HiddenDenied {
			cmd = "<hidden: sudo>"
		}
	}

	r := &row{}
	r.add(roleMuted, marker)
	r.add(roleDefault, " ")
	addCol(r, roleAccent, strconv.Itoa(int(b.Socket.Local.Port)), 6)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, b.Socket.Proto.String(), 5)
	r.add(roleDefault, " ")
	if connections {
		addCol(r, roleMuted, b.Socket.Local.String(), l.localWidth)
		r.add(roleDefault, " ")
		remote := "-"
		if b.Socket.Remote.Port != 0 {
			remote = m.remoteDisplay(b.Socket.Remote, l.remoteWidth)
		}
		addCol(r, remoteRole(b), remote, l.remoteWidth)
	} else {
		addCol(r, roleDefault, b.Socket.Local.String(), l.addressWidth)
	}
	r.add(roleDefault, " ")
	addCol(r, stateRole(b.Socket.State), string(b.Socket.State), 12)
	r.add(roleDefault, " ")
	if connections && l.showSeen {
		addColRight(r, roleNote, m.seenText(b), 6)
		r.add(roleDefault, " ")
	}
	addCol(r, roleDefault, pid, 7)
	r.add(roleDefault, " ")
	if l.showUser {
		addCol(r, roleMuted, user, 9)
		r.add(roleDefault, " ")
	}
	addCol(r, roleDefault, cmd, l.procWidth)
	if !connections {
		if l.showAge {
			r.add(roleDefault, " ")
			addColRight(r, roleDefault, age, 7)
		}
		r.add(roleDefault, " ")
		addColRight(r, roleConn, strconv.Itoa(b.Conns), 6)
	}
	if l.showNotes {
		notes := noteText(b)
		if budget := w - r.width() - 1; budget > 0 && notes != "" {
			r.add(roleDefault, " ")
			r.add(roleNote, truncate(notes, budget))
		}
	}

	if i == m.activeSel() {
		plain := r.finish(theme{color: false}, w)
		return m.style.paint(roleSelected, plain)
	}
	return r.finish(m.style, w)
}

func (m *Model) statusLine(w int) string {
	if m.summary {
		left := m.currentStatus()
		if left == "" && m.filter != "" {
			left = "filter " + strconv.Quote(m.filter)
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

	left := m.currentStatus()
	if left == "" {
		switch {
		case m.paused:
			left = "paused"
		case m.lastRefresh.IsZero() && m.loading:
			left = "loading..."
		case m.filter != "":
			left = "filter " + strconv.Quote(m.filter)
		case m.activePane() == paneConnections && (!m.twoPane() || m.zoom):
			left = joinHints(m.peerChurnText(), m.hiddenOwnerHint(), m.connectionScopeHint())
		default:
			left = joinHints(m.hiddenOwnerHint(), m.connectionScopeHint())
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
	if m.netReady && w < 110 {
		parts := m.netRateParts(false)
		if right != "" {
			parts = append(parts, rowPart{text: " · ", role: roleMuted}, rowPart{text: right, role: roleMuted})
		}
		if m.addRightParts(r, parts, w) {
			return r.finish(m.style, w)
		}
	}
	m.addRight(r, right, w)
	return r.finish(m.style, w)
}

func (m *Model) peerChurnText() string {
	parts := make([]string, 0, 2)
	if peers := peerSummary(m.filteredConnections, 2); peers != "" {
		parts = append(parts, "peers "+peers)
	}
	newN, closedN := m.churnNew, m.churnClosed
	if m.zoom {
		if sel := m.selectedListenerBinding(); sel != nil {
			newN, closedN = m.churnForListener(*sel)
		}
	}
	if !m.outboundOnly {
		if c := churnText(newN, closedN); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, " · ")
}

func (m *Model) hiddenOwnerHint() string {
	n, denied := 0, false
	for _, b := range m.activeRows() {
		if b.Hidden {
			n++
			denied = denied || b.HiddenDenied
		}
	}
	if n == 0 {
		return ""
	}
	if denied {
		return fmt.Sprintf("%d owner(s) hidden · run with sudo", n)
	}
	return fmt.Sprintf("%d owner(s) hidden", n)
}

func joinHints(parts ...string) string {
	nonempty := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			nonempty = append(nonempty, part)
		}
	}
	return strings.Join(nonempty, " · ")
}

func (m *Model) footerLine(w int, connections bool) string {
	if m.confirm {
		b := m.selectedListenerBinding()
		if b == nil {
			return m.style.paint(roleError, pad("Kill? [y/N]", w))
		}
		n := len(b.Processes)
		what := "process"
		if n != 1 {
			what = fmt.Sprintf("%d processes", n)
		}
		pid := 0
		if n > 0 {
			pid = b.Processes[0].PID
		}
		suffix := ""
		if b.Hint != "" {
			suffix = "  (forwarder; workload keeps running)"
		}
		line := fmt.Sprintf("Kill %s on :%d (PID %d)? [y/N]%s", what, b.Socket.Local.Port, pid, suffix)
		return m.style.paint(roleError, pad(line, w))
	}
	if m.filterMode {
		line := fmt.Sprintf("Filter: %s_   (enter apply · esc clear)", m.filter)
		return m.style.paint(roleAccent, pad(line, w))
	}
	line := "j/k move · r refresh · / filter · x kill · enter details · c connections · C all conns · O outbound · E summary · p pause · ? help · q quit"
	switch {
	case m.outboundOnly:
		line = "j/k move · r refresh · / filter · enter details · O all · E summary · c listeners · p pause · ? help · q quit"
	case m.allConns:
		line = "j/k move · r refresh · / filter · enter details · O outbound · E summary · c listeners · p pause · ? help · q quit"
	case m.zoom && connections:
		appKey := "A app"
		if m.appScope {
			appKey = "A port"
		}
		line = "j/k move · tab listeners · z split · " + appKey + " · enter details · / filter · p pause · ? help · q quit"
	case m.zoom:
		appKey := "A app"
		if m.appScope {
			appKey = "A port"
		}
		line = "j/k move · tab connections · z split · " + appKey + " · x kill · enter details · / filter · p pause · ? help · q quit"
	case connections:
		line = "j/k move · r refresh · / filter · enter details · O outbound · E summary · c listeners · p pause · ? help · q quit"
	}
	if m.summaryBack != nil {
		line = strings.Replace(line, "E summary", "E back", 1)
	}
	if w >= 100 {
		line = strings.Replace(line, "? help", "D dns · ? help", 1)
	}
	if w >= 140 {
		line = strings.Replace(line, "D dns", "D dns · u udp", 1)
	}
	if nettop.Supported() && w >= 120 {
		line = strings.Replace(line, "? help", "B bandwidth · ? help", 1)
	}
	return m.style.paint(roleMuted, pad(line, w))
}

// --- two-pane service inspector ---

func paneWidths(w int) (left, right int) {
	left = w * 45 / 100
	if left < 42 {
		left = 42
	}
	if left > 60 {
		left = 60
	}
	return left, w - left - 1
}

func remoteWidth(right int) int {
	w := right - 28 // marker + spaces + state(11) + pid(6) + seen(6)
	if w > 24 {
		w = 24
	}
	if w < 10 {
		w = 10
	}
	return w
}

func (m *Model) renderTwoPane(w, h int) string {
	leftW, rightW := paneWidths(w)
	body := h - 10
	if body < 1 {
		body = 1
	}

	lines := make([]string, 0, h)
	lines = append(lines, m.twoPaneTitle(w), m.separator(w))
	lines = append(lines, m.paneLine(m.leftPaneHeader(leftW), m.rightPaneHeader(rightW)))

	cmdLines := m.rightCommandLines(rightW)
	for i := 0; i < 2; i++ {
		right := strings.Repeat(" ", rightW)
		if i < len(cmdLines) {
			right = m.style.paint(roleMuted, pad(cmdLines[i], rightW))
		}
		lines = append(lines, m.paneLine(strings.Repeat(" ", leftW), right))
	}
	lines = append(lines, m.paneLine(strings.Repeat(" ", leftW), m.rightPeersLine(rightW)))

	lines = append(lines, m.paneLine(m.leftColumns(leftW), m.rightColumns(rightW)))

	for i := 0; i < body; i++ {
		left := strings.Repeat(" ", leftW)
		lidx := m.listenerOff + i
		if lidx < len(m.filteredListeners) {
			left = m.leftRow(lidx, m.filteredListeners[lidx], leftW)
		} else if i == 0 && len(m.filteredListeners) == 0 {
			msg := "  no listeners"
			if m.lastRefresh.IsZero() && m.loading {
				msg = "  loading..."
			}
			left = m.style.paint(roleMuted, pad(msg, leftW))
		}

		right := strings.Repeat(" ", rightW)
		cidx := m.connOff + i
		if cidx < len(m.filteredConnections) {
			right = m.rightRow(cidx, m.filteredConnections[cidx], rightW)
		} else if i == 0 && len(m.filteredConnections) == 0 {
			msg := "  select a listener"
			if m.selectedListenerBinding() != nil {
				msg = "  no active connections"
			}
			right = m.style.paint(roleMuted, pad(msg, rightW))
		}

		lines = append(lines, m.paneLine(left, right))
	}

	lines = append(lines, m.separator(w), m.statusLine(w), m.footerTwoPane(w))
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) paneLine(left, right string) string {
	return left + m.style.paint(roleMuted, "│") + right
}

func (m *Model) rightPeersLine(w int) string {
	parts := make([]string, 0, 2)
	if peers := peerSummary(m.filteredConnections, 3); peers != "" {
		parts = append(parts, "peers "+peers)
	}
	if sel := m.selectedListenerBinding(); sel != nil && !m.appScope {
		if c := churnText(m.churnForListener(*sel)); c != "" {
			parts = append(parts, c)
		}
	}
	if len(parts) == 0 {
		return strings.Repeat(" ", w)
	}
	return m.style.paint(roleMuted, pad("  "+strings.Join(parts, " · "), w))
}

func (m *Model) twoPaneTitle(w int) string {
	r := &row{}
	r.add(roleAccent, "portdx")
	r.add(roleDefault, "  ")
	r.add(roleHeader, m.opt.Title)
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

func (m *Model) leftPaneHeader(w int) string {
	r := &row{}
	kind := roleMuted
	if m.focus == paneListeners {
		kind = roleAccent
	}
	r.add(kind, "LISTENERS")
	r.add(roleMuted, fmt.Sprintf("  %d", len(m.filteredListeners)))
	return r.finish(m.style, w)
}

func (m *Model) rightPaneHeader(w int) string {
	r := &row{}
	kind := roleMuted
	if m.focus == paneConnections {
		kind = roleAccent
	}
	r.add(kind, "CONNECTIONS")
	sel := m.selectedListenerBinding()
	if sel == nil {
		return r.finish(m.style, w)
	}

	localN := len(m.localConnectionsForListener(*sel))
	appN := len(m.appConnectionsForListener(*sel))
	suffix := fmt.Sprintf("(%d)", localN)
	if appN > localN {
		suffix = fmt.Sprintf("(%d local · %d app)", localN, appN)
	}

	port := fmt.Sprintf(":%d", sel.Socket.Local.Port)
	r.add(roleDefault, "  ")
	r.add(kind, port)
	r.add(roleDefault, "  ")
	cmd := processSummary(*sel)
	if cmd == "" {
		cmd = "-"
	}
	budget := w - textWidth("CONNECTIONS  ") - textWidth(port) - textWidth(suffix) - 4
	if budget < 8 {
		budget = 8
	}
	r.add(roleDefault, truncate(cmd, budget))
	r.add(roleMuted, "  "+suffix)
	return r.finish(m.style, w)
}

func (m *Model) rightCommandLines(w int) []string {
	sel := m.selectedListenerBinding()
	if sel == nil {
		return nil
	}
	if len(sel.Processes) == 0 {
		if sel.Hidden {
			if sel.HiddenUser != "" {
				owner := "  <owner hidden: " + sel.HiddenUser + "-owned socket>"
				if sel.HiddenDenied {
					return []string{owner, "  run as root (sudo) to resolve the PID"}
				}
				return []string{owner}
			}
			return []string{"  <owner hidden>"}
		}
		return nil
	}

	cmd := sel.Processes[0].Cmd
	if cmd == "" {
		return nil
	}
	if len(sel.Processes) > 1 {
		cmd = fmt.Sprintf("%s (+%d more)", cmd, len(sel.Processes)-1)
	}

	inner := w - 2
	if inner < 8 {
		inner = 8
	}
	lines := wrapLine(cmd, inner)
	if len(lines) > 2 {
		lines = lines[:2]
		lines[1] = runewidth.Truncate(lines[1], inner-3, "") + "..."
	}
	for i := range lines {
		lines[i] = "  " + truncate(lines[i], inner)
	}
	return lines
}

func (m *Model) leftColumns(w int) string {
	procW := w - 21
	if m.appScope {
		procW -= 6
	}

	r := &row{}
	r.add(roleHeader, "  ")
	addCol(r, roleHeader, "PORT", 6)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "PROTO", 5)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "PROCESS", procW)
	r.add(roleDefault, " ")
	addColRight(r, roleHeader, "CONNS", 5)
	if m.appScope {
		r.add(roleDefault, " ")
		addColRight(r, roleHeader, "APP", 5)
	}
	return r.finish(m.style, w)
}

func (m *Model) rightColumns(w int) string {
	r := &row{}
	r.add(roleHeader, "  ")
	if m.appScope {
		lw, rw, gw := m.appWidths(w)
		addCol(r, roleHeader, "LOCAL", lw)
		r.add(roleDefault, " ")
		addCol(r, roleHeader, "REMOTE", rw)
		if gw > 0 {
			r.add(roleDefault, " ")
			addCol(r, roleHeader, "GEO", gw)
		}
		r.add(roleDefault, " ")
		addCol(r, roleHeader, "STATE", 11)
		r.add(roleDefault, " ")
		addColRight(r, roleHeader, "SEEN", 6)
		return r.finish(m.style, w)
	}

	rw := remoteWidth(w)
	addCol(r, roleHeader, "REMOTE", rw)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "STATE", 11)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "PID", 6)
	r.add(roleDefault, " ")
	addColRight(r, roleHeader, "SEEN", 6)
	return r.finish(m.style, w)
}

func (m *Model) geoWidth(w int) int {
	if !m.geoEnabled {
		return 0
	}
	switch {
	case w >= 110:
		return 24
	case w >= 95:
		return 18
	case w >= 85:
		return 14
	default:
		return 0
	}
}

func (m *Model) appWidths(w int) (localW, remoteW, geoW int) {
	remaining := w - 22 // marker(2) + separators(3) + state(11) + seen(6)
	geoW = m.geoWidth(w)
	if geoW > 0 {
		remaining -= geoW + 1
	}
	if remaining < 20 {
		remaining = 20
	}
	localW = remaining * 40 / 100
	if localW < 10 {
		localW = 10
	}
	remoteW = remaining - localW
	if remoteW < 10 {
		remoteW = 10
		localW = remaining - remoteW
		if localW < 0 {
			localW = 0
		}
	}
	return localW, remoteW, geoW
}

func (m *Model) leftRow(i int, b model.Binding, w int) string {
	selected := i == m.listenerSel
	marker := " "
	if selected {
		marker = ">"
	}

	cmd := processSummary(b)
	if cmd == "" {
		cmd = "-"
	}
	procW := w - 21
	if m.appScope {
		procW -= 6
	}

	r := &row{}
	r.add(roleMuted, marker)
	r.add(roleDefault, " ")
	addCol(r, roleAccent, strconv.Itoa(int(b.Socket.Local.Port)), 6)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, b.Socket.Proto.String(), 5)
	r.add(roleDefault, " ")
	addCol(r, roleDefault, cmd, procW)
	r.add(roleDefault, " ")
	addColRight(r, roleConn, strconv.Itoa(b.Conns), 5)
	if m.appScope {
		r.add(roleDefault, " ")
		addColRight(r, roleAccent, strconv.Itoa(m.appCount(b)), 5)
	}

	if selected && m.focus == paneListeners {
		plain := r.finish(theme{color: false}, w)
		return m.style.paint(roleSelected, plain)
	}
	return r.finish(m.style, w)
}

func (m *Model) rightRow(i int, b model.Binding, w int) string {
	selected := i == m.connSel
	marker := " "
	if selected {
		marker = ">"
	}

	r := &row{}
	r.add(roleMuted, marker)
	r.add(roleDefault, " ")

	if m.appScope {
		lw, rw, gw := m.appWidths(w)
		addCol(r, roleDefault, b.Socket.Local.String(), lw)
		r.add(roleDefault, " ")
		remote := "-"
		if b.Socket.Remote.Port != 0 {
			remote = m.remoteDisplay(b.Socket.Remote, rw)
		}
		addCol(r, remoteRole(b), remote, rw)
		if gw > 0 {
			r.add(roleDefault, " ")
			geo := "-"
			if b.Geo != nil {
				if note := b.Geo.Short(); note != "" {
					geo = note
				}
			}
			addCol(r, roleTx, geo, gw)
		}
		r.add(roleDefault, " ")
		addCol(r, stateRole(b.Socket.State), string(b.Socket.State), 11)
		r.add(roleDefault, " ")
		addColRight(r, roleNote, m.seenText(b), 6)
	} else {
		rw := remoteWidth(w)
		remote := "-"
		if b.Socket.Remote.Port != 0 {
			remote = m.remoteDisplay(b.Socket.Remote, rw)
		}
		addCol(r, remoteRole(b), remote, rw)
		r.add(roleDefault, " ")
		addCol(r, stateRole(b.Socket.State), string(b.Socket.State), 11)
		r.add(roleDefault, " ")
		addCol(r, roleDefault, pidText(b), 6)
		r.add(roleDefault, " ")
		addColRight(r, roleNote, m.seenText(b), 6)
	}

	if selected && m.focus == paneConnections {
		plain := r.finish(theme{color: false}, w)
		return m.style.paint(roleSelected, plain)
	}
	return r.finish(m.style, w)
}

func (m *Model) remoteDisplay(addr model.Addr, width int) string {
	if host := m.hostFor(addr); host != "" {
		return hostPort(host, addr.Port, width)
	}
	return addr.String()
}

func hostPort(host string, port uint16, width int) string {
	suffix := ":" + strconv.Itoa(int(port))
	if width <= 0 {
		return host + suffix
	}
	if budget := width - textWidth(suffix); budget > 0 {
		return truncate(host, budget) + suffix
	}
	return truncate(suffix, width)
}

func remoteRole(b model.Binding) role {
	switch classifyRemote(b.Socket.Remote) {
	case remoteExternal:
		return roleConn
	case remoteLAN:
		return roleNote
	case remoteLoopback:
		return roleMuted
	default:
		return roleDefault
	}
}

func (m *Model) seenText(b model.Binding) string {
	age, ok := m.seenFor(b)
	if !ok {
		return "-"
	}
	if age < 5*time.Second {
		return "new"
	}
	return humanAge(age)
}

func (m *Model) footerTwoPane(w int) string {
	if m.confirm {
		return m.footerLine(w, false)
	}
	if m.filterMode {
		return m.footerLine(w, false)
	}
	appKey := "A app"
	if m.appScope {
		appKey = "A port"
	}
	line := "j/k move · tab connections · x kill · " + appKey + " · enter details · / filter · z zoom · C all · O outbound · E summary · D dns · p pause · ? help · q quit"
	if m.focus == paneConnections {
		line = "j/k move · tab listeners · " + appKey + " · enter details · / filter · z zoom · C all · O outbound · E summary · D dns · p pause · ? help · q quit"
	}
	if w >= 140 {
		line = strings.Replace(line, "D dns", "D dns · u udp", 1)
	}
	if nettop.Supported() && w >= 120 {
		line = strings.Replace(line, "? help", "B bandwidth · ? help", 1)
	}
	return m.style.paint(roleMuted, pad(line, w))
}

func (m *Model) renderBandwidth(w, h int) string {
	lines := make([]string, 0, h)
	lines = append(lines, m.bandwidthTitle(w), m.separator(w), m.bandwidthColumns(w))

	body := m.bandwidthBodyRows()
	end := m.bandwidthOff + body
	if end > len(m.bandwidthRows) {
		end = len(m.bandwidthRows)
	}
	for i := m.bandwidthOff; i < end; i++ {
		lines = append(lines, m.bandwidthRowLine(m.bandwidthRows[i], w))
	}
	if len(m.bandwidthRows) == 0 {
		msg := "waiting for process counters..."
		kind := roleMuted
		if m.bandwidthErr != "" {
			msg = "nettop: " + m.bandwidthErr
			kind = roleError
		} else if !m.bandwidthPending {
			msg = "no process network activity"
		}
		lines = append(lines, m.style.paint(kind, pad("  "+msg, w)))
	}
	for len(lines) < h-3 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator(w), m.statusLine(w), m.bandwidthFooter(w))
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) bandwidthTitle(w int) string {
	r := &row{}
	r.add(roleAccent, "portdx")
	r.add(roleDefault, "  ")
	r.add(roleHeader, m.opt.Title)
	r.add(roleDefault, "  ")
	r.add(roleAccent, "process bandwidth")
	r.add(roleMuted, "  (macOS)")
	if len(m.bandwidthAllRows) > 0 {
		r.add(roleMuted, fmt.Sprintf("  %d shown", len(m.bandwidthRows)))
		if m.bandwidthLive > 0 {
			r.add(roleMuted, fmt.Sprintf(" · %d live", m.bandwidthLive))
		}
	}
	r.add(roleMuted, "  sort "+m.bandwidthSort.String())
	if m.bandwidthAll {
		r.add(roleMuted, " · all")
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

func (m *Model) bandwidthColumns(w int) string {
	procW := w - 70
	if procW < 10 {
		procW = 10
	}
	r := &row{}
	r.add(roleHeader, "  ")
	addCol(r, roleHeader, "PROCESS", procW)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "PID", 7)
	r.add(roleDefault, " ")
	addColRight(r, roleHeader, "AGE", 7)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "↓ RATE", 12)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "↑ RATE", 12)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "↓ TOTAL", 12)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "↑ TOTAL", 12)
	return r.finish(m.style, w)
}

func (m *Model) bandwidthRowLine(entry bandwidthRow, w int) string {
	procW := w - 70
	if procW < 10 {
		procW = 10
	}
	marker, markerRole := "○ ", roleMuted
	if entry.RXRate+entry.TXRate > 0 {
		marker, markerRole = "● ", roleRx
	}
	age := "-"
	if !entry.Start.IsZero() {
		age = humanAge(time.Since(entry.Start))
	}
	r := &row{}
	r.add(markerRole, marker)
	addCol(r, roleDefault, entry.Name, procW)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, strconv.Itoa(entry.PID), 7)
	r.add(roleDefault, " ")
	addColRight(r, roleMuted, age, 7)
	r.add(roleDefault, " ")
	addCol(r, roleRx, formatBitRate(entry.RXRate), 12)
	r.add(roleDefault, " ")
	addCol(r, roleTx, formatBitRate(entry.TXRate), 12)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, formatBytes(entry.RXTotal), 12)
	r.add(roleDefault, " ")
	addCol(r, roleMuted, formatBytes(entry.TXTotal), 12)
	return r.finish(m.style, w)
}

func (m *Model) bandwidthFooter(w int) string {
	line := "j/k scroll · s sort · a all/traffic · r refresh · B/esc close · p pause · ? help · q quit"
	if m.bandwidthIdle > 0 && w >= 120 {
		line += fmt.Sprintf(" · %d idle hidden", m.bandwidthIdle)
	}
	if w >= 140 {
		line += " · ● live ○ history"
	}
	return m.style.paint(roleMuted, pad(line, w))
}

func (m *Model) renderSummary(w, h int) string {
	rows := m.summaryDisplayRows()
	lines := make([]string, 0, h)
	lines = append(lines, m.summaryTitle(w), m.separator(w), m.summaryColumns(w))

	body := h - 6
	if body < 1 {
		body = 1
	}
	end := m.summaryOff + body
	if end > len(rows) {
		end = len(rows)
	}
	for i := m.summaryOff; i < end; i++ {
		lines = append(lines, m.summaryRow(i, rows[i], w))
	}
	if len(rows) == 0 {
		msg := "  no external endpoints"
		if m.loading && m.lastRefresh.IsZero() {
			msg = "  loading..."
		}
		lines = append(lines, m.style.paint(roleMuted, pad(msg, w)))
	}
	for len(lines) < h-3 {
		lines = append(lines, "")
	}
	lines = append(lines, m.separator(w), m.statusLine(w), m.summaryFooter(w))
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) summaryTitle(w int) string {
	rows := m.summaryDisplayRows()
	total := 0
	for _, s := range rows {
		total += s.Conns
	}
	r := &row{}
	r.add(roleAccent, "portdx")
	r.add(roleDefault, "  ")
	r.add(roleHeader, m.opt.Title)
	r.add(roleDefault, "  ")
	r.add(roleAccent, "external endpoints")
	if m.rdnsOn {
		r.add(roleMuted, " (dns)")
	}
	count := fmt.Sprintf("%d endpoints · %d conns", len(rows), total)
	if m.netReady && w >= 120 {
		prefix := []rowPart{{text: count, role: roleMuted}, {text: " · ", role: roleMuted}}
		for _, withSpark := range []bool{true, false} {
			parts := append([]rowPart{}, prefix...)
			parts = append(parts, m.netRateParts(withSpark)...)
			if m.addRightParts(r, parts, w) {
				return r.finish(m.style, w)
			}
		}
	}
	m.addRight(r, count, w)
	return r.finish(m.style, w)
}

func (m *Model) summaryColumns(w int) string {
	hostW := m.summaryHostWidth(w)
	geoW := summaryGeoWidth(w)
	appW := w - 45 - geoW
	if hostW > 0 {
		appW -= hostW + 1
	}
	if geoW > 0 {
		appW--
	}
	if appW < 6 {
		appW = 6
	}
	r := &row{}
	r.add(roleHeader, "  ")
	addCol(r, roleHeader, "REMOTE", 24)
	if hostW > 0 {
		r.add(roleDefault, " ")
		addCol(r, roleHeader, "HOST", hostW)
	}
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "SERVICE", 10)
	if geoW > 0 {
		r.add(roleDefault, " ")
		addCol(r, roleHeader, "GEO", geoW)
	}
	r.add(roleDefault, " ")
	addColRight(r, roleHeader, "CONNS", 6)
	r.add(roleDefault, " ")
	addCol(r, roleHeader, "APPS", appW)
	return r.finish(m.style, w)
}

func summaryGeoWidth(w int) int {
	switch {
	case w >= 200:
		return 22
	case w >= 160:
		return 18
	case w >= 130:
		return 15
	default:
		return 0
	}
}

func (m *Model) summaryHostWidth(w int) int {
	if !m.rdnsOn {
		return 0
	}
	switch {
	case w >= 180:
		return 40
	case w >= 150:
		return 30
	case w >= 120:
		return 24
	default:
		return 0
	}
}

func (m *Model) summaryRow(i int, s endpointSummary, w int) string {
	selected := i == m.summarySel
	marker := " "
	if selected {
		marker = ">"
	}
	service := s.Service
	if service == "" {
		service = "-"
	}
	apps := strings.Join(s.Apps, ", ")
	if apps == "" {
		apps = "-"
	}
	hostW := m.summaryHostWidth(w)
	geoW := summaryGeoWidth(w)
	appW := w - 45 - geoW
	if hostW > 0 {
		appW -= hostW + 1
	}
	if geoW > 0 {
		appW--
	}
	if appW < 6 {
		appW = 6
	}
	host := "-"
	if s.Host != "" {
		host = s.Host
	}
	geo := "-"
	if note := s.Geo.Short(); note != "" {
		geo = note
	}

	r := &row{}
	r.add(roleMuted, marker)
	r.add(roleDefault, " ")
	addCol(r, roleConn, s.Remote.String(), 24)
	if hostW > 0 {
		r.add(roleDefault, " ")
		addCol(r, roleMuted, host, hostW)
	}
	r.add(roleDefault, " ")
	addCol(r, roleMuted, service, 10)
	if geoW > 0 {
		r.add(roleDefault, " ")
		addCol(r, roleMuted, geo, geoW)
	}
	r.add(roleDefault, " ")
	addColRight(r, roleConn, strconv.Itoa(s.Conns), 6)
	r.add(roleDefault, " ")
	addCol(r, roleDefault, apps, appW)

	if selected {
		plain := r.finish(theme{color: false}, w)
		return m.style.paint(roleSelected, plain)
	}
	return r.finish(m.style, w)
}

func (m *Model) summaryFooter(w int) string {
	if m.filterMode {
		line := fmt.Sprintf("Filter: %s_   (enter apply · esc clear)", m.filter)
		return m.style.paint(roleAccent, pad(line, w))
	}
	line := "j/k move · enter show connections · / filter · E back · D dns · p pause · ? help · q quit"
	if nettop.Supported() && w >= 120 {
		line = strings.Replace(line, "? help", "B bandwidth · ? help", 1)
	}
	return m.style.paint(roleMuted, pad(line, w))
}

func (m *Model) renderHelp(w, h int) string {
	lines := []string{
		"portdx help",
		strings.Repeat("─", w),
		"",
		"  j / down      move down",
		"  k / up        move up",
		"  tab           switch panes (wide terminals)",
		"  g / G         top / bottom",
		"  /             filter the active pane",
		"  r             refresh now",
		"  enter         open details popup",
		"  x             kill the selected listener",
		"  c             toggle the connections pane",
		"  A             toggle app/port scope (app by default)",
		"  O             outbound-only view (client-side sockets)",
		"  D             reverse-DNS names for remote peers",
		"  u             include UDP sockets (toggle)",
		"  E             external endpoint summary",
		"  E / esc       back to summary after a drill-down",
		"  z             zoom the focused pane / split",
		"  C             all connections (toggle)",
		"  T             topology view (apps → listeners → peers)",
		"  p             pause or resume live refresh",
		"  q / ctrl-c    quit",
		"",
		"  Notes: dual-stack, reuseport, shared socket, forwarded.",
		"  Connections are read-only; kill from the listeners pane.",
		"  Client-only processes (no listener) appear in C all or O outbound.",
		"  Churn is +new/-closed since the last refresh; peers group by remote IP.",
		"  App scope orders external (cyan), LAN (yellow), loopback (dim) peers.",
		"  Host rates are machine-wide, exclude loopback, and sparkline the last 10 samples.",
		"  D reverse DNS is opt-in, cached per IP, and shown as informational.",
		"",
		"  ? or esc to close",
	}
	if nettop.Supported() {
		withBandwidth := make([]string, 0, len(lines)+1)
		for _, line := range lines {
			if strings.HasPrefix(line, "  p ") {
				withBandwidth = append(withBandwidth, "  B             process bandwidth (macOS)")
			}
			withBandwidth = append(withBandwidth, line)
		}
		lines = withBandwidth
	}
	lines = fitLines(lines, w, h)
	lines[0] = m.style.paint(roleHeader, lines[0])
	if len(lines) > 1 {
		lines[1] = m.style.paint(roleMuted, lines[1])
	}
	return strings.Join(lines, "\n")
}

func (m *Model) renderDetailsOverlay(w, h int) string {
	base := strings.Split(m.renderBase(w, h), "\n")
	for len(base) < h {
		base = append(base, "")
	}
	if len(base) > h {
		base = base[:h]
	}

	boxW := w * 3 / 4
	if boxW > 100 {
		boxW = 100
	}
	if boxW < 60 {
		boxW = 60
	}
	if boxW > w-4 {
		boxW = w - 4
	}
	innerW := boxW - 4

	content := m.detailsContent(innerW)
	maxRows := h - 8
	if twoThirds := h*2/3 - 3; twoThirds < maxRows {
		maxRows = twoThirds
	}
	if maxRows < 1 {
		maxRows = 1
	}
	rows := min(len(content), maxRows)
	maxOff := max(0, len(content)-rows)
	off := m.detailsOff
	if off > maxOff {
		off = maxOff
	}
	if off < 0 {
		off = 0
	}
	visible := content[off : off+rows]

	boxH := rows + 3
	top := (h - boxH) / 2
	if top < 0 {
		top = 0
	}
	left := (w - boxW) / 2
	if left < 0 {
		left = 0
	}

	title := " Details "
	fill := boxW - 2 - textWidth(title) - 1
	if fill < 0 {
		fill = 0
	}
	lines := make([]string, 0, boxH)
	lines = append(lines,
		m.style.paint(roleMuted, "┌─")+
			m.style.paint(roleHeader, title)+
			m.style.paint(roleMuted, strings.Repeat("─", fill)+"┐"))
	for _, line := range visible {
		lines = append(lines,
			m.style.paint(roleMuted, "│ ")+
				pad(truncate(line, innerW), innerW)+
				m.style.paint(roleMuted, " │"))
	}

	footer := "enter/esc close"
	if maxOff > 0 {
		footer = fmt.Sprintf("enter/esc close · j/k scroll · %d-%d of %d", off+1, off+rows, len(content))
	}
	lines = append(lines,
		m.style.paint(roleMuted, "│ ")+
			m.style.paint(roleMuted, pad(truncate(footer, innerW), innerW))+
			m.style.paint(roleMuted, " │"))
	lines = append(lines, m.style.paint(roleMuted, "└"+strings.Repeat("─", boxW-2)+"┘"))

	for i, line := range lines {
		row := top + i
		if row < 0 || row >= h {
			continue
		}
		base[row] = overlayStyledLine(base[row], line, left, boxW, w)
	}
	return strings.Join(base, "\n")
}

func (m *Model) detailsContent(innerW int) []string {
	b := m.selectedBinding()
	if b == nil {
		return []string{"no row selected"}
	}
	detail := *b
	if host := m.hostFor(detail.Socket.Remote); host != "" {
		detail.RemoteHost = host
	}
	var buf bytes.Buffer
	output.Print(&buf, []model.Binding{detail}, output.Options{Long: true})

	var lines []string
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		lines = append(lines, wrapLine(line, innerW)...)
	}
	if len(lines) == 0 {
		return []string{"no details"}
	}
	return lines
}

func overlayStyledLine(base, popup string, left, width, total int) string {
	base = padStyled(base, total)
	return sliceANSI(base, 0, left) + popup + sliceANSI(base, left+width, total)
}

func padStyled(s string, width int) string {
	if n := width - styledWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func styledWidth(s string) int {
	width := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < '@' || s[i] > '~') {
				i++
			}
			if i < len(s) {
				i++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		width += runewidth.RuneWidth(r)
		i += size
	}
	return width
}

// sliceANSI returns the visible columns [start,end) while preserving ANSI
// styles. It reapplies the style active at the cut and resets at the end.
func sliceANSI(s string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end < start {
		return ""
	}
	var b strings.Builder
	active := ""
	activeAtStart := ""
	col := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < '@' || s[j] > '~') {
				j++
			}
			if j < len(s) {
				j++
			}
			seq := s[i:j]
			b.WriteString(seq)
			if seq == "\x1b[0m" {
				active = ""
			} else {
				active = seq
			}
			i = j
			continue
		}
		if col == start {
			activeAtStart = active
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		rw := runewidth.RuneWidth(r)
		if col >= start && col+rw <= end {
			b.WriteString(s[i : i+size])
		}
		col += rw
		i += size
		if col >= end {
			break
		}
	}
	out := b.String()
	if start > 0 && activeAtStart != "" {
		out = activeAtStart + out
	}
	return out + "\x1b[0m"
}

func wrapLine(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	if textWidth(s) <= w {
		return []string{s}
	}
	var out []string
	var b strings.Builder
	width := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if width+rw > w && b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
			width = 0
		}
		b.WriteRune(r)
		width += rw
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

func fitLines(lines []string, w, h int) []string {
	if len(lines) > h {
		lines = lines[:h]
	}
	out := make([]string, 0, h)
	for _, line := range lines {
		out = append(out, truncate(line, w))
	}
	for len(out) < h {
		out = append(out, "")
	}
	return out
}

func stateRole(s model.State) role {
	switch s {
	case model.Listen:
		return roleListen
	case model.Established:
		return roleDefault
	case model.CloseWait, model.Closing, model.LastAck, model.SynSent, model.SynRecv:
		return roleNote
	case model.TimeWait:
		return roleMuted
	case model.Close:
		return roleError
	default:
		return roleDefault
	}
}

func isErrorStatus(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "error") || strings.Contains(l, "fail") || strings.Contains(l, "refus")
}

func noteText(b model.Binding) string {
	var notes []string
	if b.Hint != "" {
		notes = append(notes, b.Hint)
	}
	if b.DualStack {
		notes = append(notes, "dual-stack")
	}
	if b.ReusePort {
		notes = append(notes, fmt.Sprintf("reuseport x%d", max(1, b.GroupSize)))
	}
	if b.Shared {
		notes = append(notes, "shared socket (fork)")
	}
	if b.Hidden {
		switch {
		case b.HiddenDenied && b.HiddenUser != "":
			notes = append(notes, "owner hidden ("+b.HiddenUser+"); run as root")
		case b.HiddenUser != "":
			notes = append(notes, "owner hidden ("+b.HiddenUser+")")
		default:
			notes = append(notes, "owner hidden")
		}
	}
	if b.CloseWait > 0 {
		notes = append(notes, fmt.Sprintf("close_wait %d", b.CloseWait))
	}
	if b.TimeWait > 0 {
		notes = append(notes, fmt.Sprintf("time_wait %d", b.TimeWait))
	}
	if note := b.Geo.Short(); note != "" {
		notes = append(notes, note)
	}
	return strings.Join(notes, ", ")
}

func processSummary(b model.Binding) string {
	if len(b.Processes) == 0 {
		return ""
	}
	p := b.Processes[0]
	if len(b.Processes) > 1 {
		return fmt.Sprintf("%s (%d)", p.DisplayName(), len(b.Processes))
	}
	return p.DisplayName()
}

func processSearch(b model.Binding) string {
	parts := make([]string, 0, len(b.Processes))
	for _, p := range b.Processes {
		parts = append(parts, p.Cmd)
	}
	return strings.Join(parts, " ")
}

func humanAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

func textWidth(s string) int {
	return runewidth.StringWidth(s)
}

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if textWidth(s) <= w {
		return s
	}
	return runewidth.Truncate(s, w, "...")
}

func pad(s string, w int) string {
	s = truncate(s, w)
	if n := w - textWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func padLeft(s string, w int) string {
	s = truncate(s, w)
	if n := w - textWidth(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}
