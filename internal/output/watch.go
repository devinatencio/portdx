package output

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"portdx/internal/model"
)

const (
	watchTwoColumnMin      = 150
	watchTwoColumnSep      = " │ "
	watchTwoColumnSepWidth = 3
)

// watchSection is one block in the compact watch dashboard. rows are already
// formatted; shown is the number of rows that fit in the current viewport.
type watchSection struct {
	name  string
	total int
	shown int
	rows  []string
}

func (s watchSection) lines() int {
	if s.total == 0 || s.shown == 0 {
		return 0
	}
	n := 1 + s.shown
	if s.shown < s.total {
		n++
	}
	return n
}

// writeWatchReport renders the compact, height-aware watch view. It keeps the
// header visible, shows every row that fits, and switches to two columns when
// the terminal has room for both connections and peers side by side.
func writeWatchReport(w io.Writer, bindings []model.Binding, opt Options) {
	width := opt.WatchWidth
	height := opt.WatchHeight
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 40
	}

	listeners, connections, draining := splitWatchBindings(bindings)
	scopes := reportScopes(connections)
	peers := reportExternalPeers(connections)

	// Build at most one terminal-height worth of rows per section. Everything
	// visible gets rendered; the fitter only trims when the totals exceed the
	// screen.
	rowCap := height
	listenerSection := watchSection{
		name:  "LISTENERS",
		total: len(listeners),
		rows:  listenerWatchRows(limitSlice(listeners, rowCap), scopes, width, opt.Color),
	}
	listenerSection.shown = len(listenerSection.rows)

	usable := height - 1 // leave the cursor on the last row
	if usable < 5 {
		usable = height
	}
	bodyHeight := usable - 5 // title, summary, blank, blank, footer
	if bodyHeight < 0 {
		bodyHeight = 0
	}

	var (
		body          []string
		timeWaitShown bool
	)
	if width >= watchTwoColumnMin && len(connections) > 0 && len(peers) > 0 {
		body, timeWaitShown = layoutWatchTwoColumn(listenerSection, connections, peers, draining, width, bodyHeight, opt, rowCap)
	} else {
		connectionSection := watchSection{
			name:  "CONNECTIONS",
			total: len(connections),
			rows:  connectionWatchRows(limitSlice(connections, rowCap), width, opt.Color),
		}
		peerSection := watchSection{
			name:  "EXTERNAL PEERS",
			total: len(peers),
			rows:  peerWatchRows(limitSlice(peers, rowCap), width, opt.Color),
		}
		connectionSection.shown = len(connectionSection.rows)
		peerSection.shown = len(peerSection.rows)
		body, timeWaitShown = layoutWatchSingleColumn(
			[]watchSection{listenerSection, peerSection, connectionSection},
			draining, width, bodyHeight, opt, rowCap,
		)
	}

	header := []string{
		watchHeaderLine(opt, width),
		watchSummaryLine(len(listeners), len(connections), len(draining), len(peers), !timeWaitShown, width, opt),
		"",
	}
	footer := []string{
		"",
		watchFooterLine(width, opt.Color),
	}

	lines := make([]string, 0, len(header)+len(body)+len(footer))
	lines = append(lines, header...)
	lines = append(lines, body...)
	lines = append(lines, footer...)
	if len(lines) > usable {
		lines = lines[:usable]
	}
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
}

func layoutWatchSingleColumn(sections []watchSection, draining []model.Binding, width, bodyHeight int, opt Options, rowCap int) ([]string, bool) {
	for watchLineCount(sections, 0, false) > bodyHeight && shrinkWatchSections(sections) {
	}

	drainRows := connectionWatchRows(limitSlice(draining, rowCap), width, opt.Color)
	drainLine := ""
	timeWaitShown := false
	if len(draining) > 0 {
		spare := bodyHeight - watchLineCount(sections, 0, false)
		for k := min(len(draining), spare); k >= 1; k-- {
			trial := watchSection{name: "TIME_WAIT", total: len(draining), rows: drainRows, shown: k}
			if watchLineCount(append(sections, trial), 0, false) <= bodyHeight {
				sections = append(sections, trial)
				timeWaitShown = true
				break
			}
		}
		if !timeWaitShown && spare >= 2 {
			drainLine = drainSummary(draining)
		}
	}

	lines := sectionLines(sections, opt.Color)
	if drainLine != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, style(opt.Color, roleDim, truncateReportText(drainLine, width)))
	}
	if len(lines) > bodyHeight {
		lines = lines[:bodyHeight]
	}
	return lines, timeWaitShown
}

func layoutWatchTwoColumn(listener watchSection, connections []model.Binding, peers []reportPeer, draining []model.Binding, width, bodyHeight int, opt Options, rowCap int) ([]string, bool) {
	avail := width - watchTwoColumnSepWidth
	if avail < 100 {
		connectionSection := watchSection{
			name:  "CONNECTIONS",
			total: len(connections),
			rows:  connectionWatchRows(limitSlice(connections, rowCap), width, opt.Color),
		}
		peerSection := watchSection{
			name:  "EXTERNAL PEERS",
			total: len(peers),
			rows:  peerWatchRows(limitSlice(peers, rowCap), width, opt.Color),
		}
		connectionSection.shown = len(connectionSection.rows)
		peerSection.shown = len(peerSection.rows)
		return layoutWatchSingleColumn([]watchSection{listener, peerSection, connectionSection}, draining, width, bodyHeight, opt, rowCap)
	}
	leftW := avail * 56 / 100
	rightW := avail - leftW

	connectionSection := watchSection{
		name:  "CONNECTIONS",
		total: len(connections),
		rows:  connectionWatchRows(limitSlice(connections, rowCap), leftW, opt.Color),
	}
	peerSection := watchSection{
		name:  "EXTERNAL PEERS",
		total: len(peers),
		rows:  peerWatchRows(limitSlice(peers, rowCap), rightW, opt.Color),
	}
	connectionSection.shown = len(connectionSection.rows)
	peerSection.shown = len(peerSection.rows)

	// Keep the listener block to roughly a third of the body so the panes get
	// the rest of the screen.
	maxTop := max(2, bodyHeight/3)
	if listener.shown > maxTop {
		listener.shown = maxTop
	}
	const minBottom = 4
	for listener.lines() > 0 && bodyHeight-listener.lines()-1 < minBottom {
		listener.shown--
	}

	topLines := sectionLines([]watchSection{listener}, opt.Color)
	bottomHeight := bodyHeight - len(topLines)
	if len(topLines) > 0 {
		bottomHeight--
	}
	if bottomHeight < 0 {
		bottomHeight = 0
	}

	leftSections := []watchSection{connectionSection}
	for watchLineCount(leftSections, 0, false) > bottomHeight && shrinkWatchSections(leftSections) {
	}
	leftLines := sectionLines(leftSections, opt.Color)
	if len(leftLines) > bottomHeight {
		leftLines = leftLines[:bottomHeight]
	}

	rightSections := []watchSection{peerSection}
	for watchLineCount(rightSections, 0, false) > bottomHeight && shrinkWatchSections(rightSections) {
	}
	drainLine := ""
	timeWaitShown := false
	if len(draining) > 0 {
		drainRows := connectionWatchRows(limitSlice(draining, rowCap), rightW, opt.Color)
		spare := bottomHeight - watchLineCount(rightSections, 0, false)
		for k := min(len(draining), spare); k >= 1; k-- {
			trial := watchSection{name: "TIME_WAIT", total: len(draining), rows: drainRows, shown: k}
			if watchLineCount(append(rightSections, trial), 0, false) <= bottomHeight {
				rightSections = append(rightSections, trial)
				timeWaitShown = true
				break
			}
		}
		if !timeWaitShown && spare >= 2 {
			drainLine = drainSummary(draining)
		}
	}
	rightLines := sectionLines(rightSections, opt.Color)
	if drainLine != "" {
		if len(rightLines) > 0 {
			rightLines = append(rightLines, "")
		}
		rightLines = append(rightLines, style(opt.Color, roleDim, truncateReportText(drainLine, rightW)))
	}
	if len(rightLines) > bottomHeight {
		rightLines = rightLines[:bottomHeight]
	}

	body := make([]string, 0, len(topLines)+bottomHeight+1)
	body = append(body, topLines...)
	if len(topLines) > 0 && bottomHeight > 0 {
		body = append(body, "")
	}
	for i := 0; i < bottomHeight; i++ {
		left := ""
		if i < len(leftLines) {
			left = leftLines[i]
		}
		right := ""
		if i < len(rightLines) {
			right = rightLines[i]
		}
		if left == "" && right == "" {
			break
		}
		body = append(body, padANSI(left, leftW)+watchTwoColumnSep+right)
	}
	return body, timeWaitShown
}

func splitWatchBindings(bindings []model.Binding) (listeners, connections, draining []model.Binding) {
	for _, b := range bindings {
		switch b.Socket.State {
		case model.Listen:
			listeners = append(listeners, b)
		case model.TimeWait:
			draining = append(draining, b)
		default:
			connections = append(connections, b)
		}
	}
	return listeners, connections, draining
}

func limitSlice[T any](items []T, n int) []T {
	if n < 0 {
		n = 0
	}
	if len(items) > n {
		return items[:n]
	}
	return items
}

func sectionLines(sections []watchSection, color bool) []string {
	var lines []string
	first := true
	for _, s := range sections {
		if s.lines() == 0 {
			continue
		}
		if !first {
			lines = append(lines, "")
		}
		first = false
		lines = append(lines, watchSectionHeading(s, color))
		lines = append(lines, s.rows[:s.shown]...)
		if s.shown < s.total {
			lines = append(lines, style(color, roleDim, fmt.Sprintf("  … %d more", s.total-s.shown)))
		}
	}
	return lines
}

func watchLineCount(sections []watchSection, fixed int, hasDrain bool) int {
	n := fixed
	first := true
	for _, s := range sections {
		if s.lines() == 0 {
			continue
		}
		if !first {
			n++
		}
		n += s.lines()
		first = false
	}
	if hasDrain {
		if !first {
			n++
		}
		n++
	}
	return n
}

// shrinkWatchSections removes a row from the largest section first so a tight
// terminal keeps some listeners, peers, and connections instead of dropping the
// connection list entirely. Ties prefer raw connections.
func shrinkWatchSections(sections []watchSection) bool {
	idx := -1
	for i := len(sections) - 1; i >= 0; i-- {
		if sections[i].shown == 0 {
			continue
		}
		if idx == -1 || sections[i].shown > sections[idx].shown {
			idx = i
		}
	}
	if idx < 0 {
		return false
	}
	sections[idx].shown--
	return true
}

func watchHeaderLine(opt Options, width int) string {
	title := opt.ReportTitle
	if title == "" {
		title = "all ports"
	}
	meta := make([]string, 0, 3)
	if opt.WatchInterval > 0 {
		meta = append(meta, "watch "+opt.WatchInterval.String())
	}
	meta = append(meta, "updated "+opt.WatchAge.Round(time.Second).String())
	meta = append(meta, "ctrl-c stop")
	metaText := strings.Join(meta, "  ·  ")
	budget := width - len("portdx  ") - len("  report  ·  ") - len(metaText)
	if budget < 8 {
		budget = 8
	}
	title = truncateReportText(title, budget)
	return fmt.Sprintf("%s  %s  %s  %s",
		style(opt.Color, rolePort, "portdx"),
		style(opt.Color, roleHeader, title),
		style(opt.Color, roleDim, "report"),
		style(opt.Color, roleDim, "·  "+metaText))
}

func watchSummaryLine(listeners, connections, draining, peers int, timeWaitHidden bool, width int, opt Options) string {
	parts := []string{
		fmt.Sprintf("%d %s", listeners, reportNoun(listeners, "listener", "listeners")),
		fmt.Sprintf("%d %s", connections, reportNoun(connections, "connection", "connections")),
	}
	if draining > 0 {
		label := "TIME_WAIT"
		if timeWaitHidden {
			label += " hidden"
		}
		parts = append(parts, fmt.Sprintf("%d %s", draining, label))
	}
	parts = append(parts, fmt.Sprintf("%d %s", peers, reportNoun(peers, "external peer", "external peers")))
	return style(opt.Color, roleDim, truncateReportText(strings.Join(parts, " · "), width))
}

func watchFooterLine(width int, color bool) string {
	plain := "filter: portdx 443 --connections --watch  ·  full report: --full  ·  explore: portdx --tui"
	if width < 100 {
		plain = "filter: portdx 443 --connections --watch  ·  --full / --tui"
	}
	return style(color, roleDim, truncateReportText(plain, width))
}

func watchSectionHeading(s watchSection, color bool) string {
	count := fmt.Sprintf("%d", s.total)
	if s.shown < s.total {
		count = fmt.Sprintf("%d, showing %d", s.total, s.shown)
	}
	return style(color, roleHeader, s.name) + "  " + style(color, roleDim, "("+count+")")
}

func listenerWatchRows(listeners []model.Binding, scopes map[reportKey]reportScope, width int, color bool) []string {
	procW := 28
	if width < 110 {
		procW = 22
	}
	noteW := width - (3 + 8 + 5 + procW + 9 + 10 + 12)
	if noteW < 8 {
		noteW = 8
	}
	widths := []int{3, 8, 5, procW, 9, 10, 0}
	rows := make([]string, 0, len(listeners))
	for _, b := range listeners {
		cells := reportListenerCells(b, scopes)
		cells[6].text = truncateReportText(cells[6].text, noteW)
		rows = append(rows, formatReportRow(cells, widths, color))
	}
	return rows
}

func connectionWatchRows(connections []model.Binding, width int, color bool) []string {
	remoteW := 30
	if width < 110 {
		remoteW = 24
	}
	procW := width - (3 + 8 + 5 + 12 + remoteW + 10)
	if procW < 8 {
		procW = 8
	}
	widths := []int{3, 8, 5, 12, remoteW, 0}
	rows := make([]string, 0, len(connections))
	for _, b := range connections {
		cells := reportConnectionCells(b)
		cells[5].text = truncateReportText(cells[5].text, procW)
		rows = append(rows, formatReportRow(cells, widths, color))
	}
	return rows
}

func peerWatchRows(peers []reportPeer, width int, color bool) []string {
	remoteW := 30
	if width < 110 {
		remoteW = 24
	}
	appsW := width - (3 + remoteW + 9 + 10 + 8)
	if appsW < 8 {
		appsW = 8
	}
	widths := []int{3, remoteW, 9, 10, 0}
	rows := make([]string, 0, len(peers))
	for _, p := range peers {
		cells, _ := reportPeerCells(p, false)
		cells[4].text = truncateReportText(cells[4].text, appsW)
		rows = append(rows, formatReportRow(cells, widths, color))
	}
	return rows
}

func drainSummary(draining []model.Binding) string {
	if len(draining) == 0 {
		return ""
	}
	counts := make(map[reportKey]int)
	for _, b := range draining {
		counts[reportKey{b.Socket.Proto, b.Socket.Local.Port}]++
	}
	type portCount struct {
		key   reportKey
		count int
	}
	list := make([]portCount, 0, len(counts))
	for key, count := range counts {
		list = append(list, portCount{key: key, count: count})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		if list[i].key.port != list[j].key.port {
			return list[i].key.port < list[j].key.port
		}
		return list[i].key.proto < list[j].key.proto
	})

	parts := make([]string, 0, 3)
	for i, pc := range list {
		if i == 3 {
			break
		}
		parts = append(parts, fmt.Sprintf(":%d %d", pc.key.port, pc.count))
	}
	line := fmt.Sprintf("TIME_WAIT  %d hidden", len(draining))
	if len(parts) > 0 {
		line += "  ·  " + strings.Join(parts, "  ·  ")
	}
	if len(list) > 3 {
		line += fmt.Sprintf("  ·  … %d more ports", len(list)-3)
	}
	return line
}

// padANSI pads s to width columns without counting ANSI color sequences.
func padANSI(s string, width int) string {
	if n := width - ansiWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func ansiWidth(s string) int {
	width := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < '@' || s[i] > '~') {
				i++
			}
			if i < len(s) {
				i++ // consume the final CSI byte
			}
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		width++
		i += size
	}
	return width
}
