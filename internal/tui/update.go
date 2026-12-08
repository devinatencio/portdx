//go:build linux || darwin

package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"portdx/internal/model"
	"portdx/internal/nettop"
)

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil

	case tea.KeyPressMsg:
		return m, m.handleKey(msg)

	case tea.PasteMsg:
		if m.filterMode {
			m.filter += msg.Content
			m.applyFilter()
		}
		return m, nil

	case bindingsMsg:
		m.loading = false
		if msg.err != nil {
			m.setStatus("error: " + msg.err.Error())
			return m, nil
		}

		prevListenerKey := ""
		if b := m.selectedListenerBinding(); b != nil {
			prevListenerKey = listenerKey(*b)
		}
		prevConnKey := ""
		if b := m.selectedConnBinding(); b != nil {
			prevConnKey = connectionKey(*b)
		}
		firstLoad := m.lastRefresh.IsZero()

		m.bindings = msg.bindings
		m.rebuildBindings()
		m.trackConnections()
		m.lastRefresh = time.Now()
		m.sampleNetwork()
		if m.summary {
			m.buildSummary()
			m.applyFilter()
		} else {
			m.filterListeners()
			m.restoreSelection(prevListenerKey, prevConnKey)
			if firstLoad && m.opt.Connections {
				m.selectBusyListener()
			}
		}
		rdns := m.rdnsCmd()
		bw := m.bandwidthCmd()
		if rdns != nil && bw != nil {
			return m, tea.Batch(rdns, bw)
		}
		if rdns != nil {
			return m, rdns
		}
		if bw != nil {
			return m, bw
		}
		return m, nil

	case bandwidthMsg:
		m.bandwidthPending = false
		if msg.err != nil {
			m.bandwidthErr = msg.err.Error()
			m.bandwidthRows = nil
			m.bandwidthAllRows = nil
			m.bandwidthIdle = 0
			m.bandwidthLive = 0
			return m, nil
		}
		m.applyBandwidth(msg.procs, msg.at)
		return m, nil

	case rdnsMsg:
		for _, ip := range msg.ips {
			delete(m.rdnsPending, ip)
			m.rdnsTried[ip] = true
		}
		for ip, host := range msg.hosts {
			if host != "" {
				m.rdnsHosts[ip] = host
			}
		}
		if m.summary {
			m.buildSummary()
		}
		return m, nil

	case tickMsg:
		cmds := make([]tea.Cmd, 0, 2)
		if !m.paused && !m.loading {
			cmds = append(cmds, m.startFetch())
		}
		if tick := m.tickCmd(); tick != nil {
			cmds = append(cmds, tick)
		}
		if len(cmds) == 0 {
			return m, nil
		}
		return m, tea.Batch(cmds...)

	case killDoneMsg:
		if msg.err != nil {
			m.setStatus("kill failed: " + msg.err.Error())
		} else {
			m.setStatus(fmt.Sprintf("killed %d process(es) on :%d", msg.count, msg.port))
		}
		return m, m.startFetch()

	default:
		return m, nil
	}
}

func (m *Model) resize(w, h int) {
	if w < 20 {
		w = 20
	}
	if h < 8 {
		h = 8
	}
	m.width, m.height = w, h
	if !m.twoPane() {
		m.zoom = false
	}
	m.applyFilter()
	m.clampBandwidth()
}

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		return tea.Quit
	}

	if m.confirm {
		switch key {
		case "y", "Y":
			m.confirm = false
			return m.killCmd()
		case "n", "N", "esc":
			m.confirm = false
			m.setStatus("kill cancelled")
		}
		return nil
	}

	if m.details {
		switch key {
		case "esc", "enter", "q":
			m.details = false
			m.detailsOff = 0
		case "j", "down":
			m.detailsOff++
		case "k", "up":
			if m.detailsOff > 0 {
				m.detailsOff--
			}
		case "g", "home":
			m.detailsOff = 0
		case "G", "end":
			m.detailsOff = 1 << 20
		case "pgdown":
			m.detailsOff += max(1, m.height-10)
		case "pgup":
			m.detailsOff -= max(1, m.height-10)
			if m.detailsOff < 0 {
				m.detailsOff = 0
			}
		}
		return nil
	}

	if m.filterMode {
		m.handleFilterKey(msg)
		return nil
	}

	if m.help {
		switch key {
		case "esc", "?", "q":
			m.help = false
		}
		return nil
	}

	if m.bandwidth {
		return m.handleBandwidthKey(msg)
	}

	if m.summary {
		return m.handleSummaryKey(msg)
	}

	if m.topology {
		return m.handleTopologyKey(msg)
	}

	switch key {
	case "q":
		return tea.Quit
	case "?":
		m.help = true
	case "/":
		m.filterMode = true
		m.filter = ""
		m.applyFilter()
	case "r":
		return m.refreshCmd()
	case "p":
		m.paused = !m.paused
		if m.paused {
			m.setStatus("paused (r refreshes once)")
		} else {
			m.setStatus("resumed")
		}
	case "tab":
		if m.twoPane() {
			if m.focus == paneListeners {
				m.focus = paneConnections
				m.setStatus("focus: connections")
			} else {
				m.focus = paneListeners
				m.setStatus("focus: listeners")
			}
			m.applyFilter()
		}
	case "c":
		m.summaryBack = nil
		if m.allConns {
			m.allConns = false
			m.showConns = false
			m.focus = paneListeners
			m.zoom = false
			m.appScope = false
			m.outboundOnly = false
			m.setStatus("listeners only")
			m.applyFilter()
			return nil
		}
		m.showConns = !m.showConns
		m.zoom = false
		m.focus = paneListeners
		if m.showConns {
			m.appScope = m.width >= twoPaneMin
			m.connSel = 0
			m.connOff = 0
			if m.appScope {
				m.setStatus("connections: selected app")
			} else {
				m.setStatus("connections")
			}
		} else {
			m.appScope = false
			m.setStatus("listeners only")
		}
		m.applyFilter()
	case "C":
		m.summaryBack = nil
		m.allConns = !m.allConns
		m.zoom = false
		m.outboundOnly = false
		if m.allConns {
			m.showConns = true
			m.appScope = false
			m.focus = paneConnections
			m.connSel = 0
			m.connOff = 0
			m.setStatus("all connections")
		} else if m.width >= twoPaneMin {
			m.showConns = true
			m.appScope = true
			m.focus = paneConnections
			m.setStatus("connections: selected app")
		} else {
			m.showConns = false
			m.appScope = false
			m.focus = paneListeners
			m.setStatus("listeners")
		}
		m.applyFilter()
	case "O":
		m.summaryBack = nil
		m.outboundOnly = !m.outboundOnly
		if m.outboundOnly {
			m.allConns = true
			m.showConns = true
			m.focus = paneConnections
			m.zoom = false
			m.appScope = false
			m.connSel = 0
			m.connOff = 0
			m.setStatus("outbound connections")
		} else {
			m.setStatus("all connections")
		}
		m.applyFilter()
	case "D":
		m.rdnsOn = !m.rdnsOn
		if m.rdnsOn {
			m.setStatus("remote hostnames on")
			return m.rdnsCmd()
		}
		m.setStatus("remote hostnames off")
	case "u":
		m.udp = !m.udp
		state := "off"
		if m.udp {
			state = "on"
		}
		m.setStatus("udp: " + state)
		return m.refreshCmd()
	case "B":
		if !nettop.Supported() {
			return nil
		}
		return m.openBandwidth()
	case "T":
		m.topology = !m.topology
		m.topoOff = 0
		if m.topology {
			m.summary = false
			m.bandwidth = false
			m.details = false
			m.help = false
			m.setStatus("topology")
		} else {
			m.setStatus("table")
		}
	case "E":
		if m.summaryBack != nil {
			m.restoreSummary()
			return nil
		}
		m.enterSummary()
	case "A":
		if !m.twoPane() {
			m.setStatus("app scope: inspector only")
			return nil
		}
		m.appScope = !m.appScope
		m.connSel = 0
		m.connOff = 0
		if m.appScope {
			m.setStatus("app connections (A for port scope)")
		} else {
			m.setStatus("port connections")
		}
		m.applyFilter()
	case "z":
		if !m.twoPane() {
			m.setStatus("zoom: inspector only")
			return nil
		}
		m.zoom = !m.zoom
		if m.zoom {
			m.setStatus("zoomed (z to split)")
		} else {
			m.setStatus("split view")
		}
		m.applyFilter()
	case "x":
		if m.activePane() != paneListeners {
			m.setStatus("kill: switch to the listeners pane with tab")
			return nil
		}
		if b := m.selectedListenerBinding(); b != nil {
			if b.Socket.State == model.Listen {
				m.confirm = true
			} else {
				m.setStatus("kill: only listening sockets can be killed")
			}
		}
	case "enter":
		if m.selectedBinding() != nil {
			m.details = true
			m.detailsOff = 0
		}
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "g", "home":
		m.selectActive(0)
	case "G", "end":
		m.selectActive(len(m.activeRows()) - 1)
	case "pgdown":
		m.move(m.bodyRows())
	case "pgup":
		m.move(-m.bodyRows())
	case "esc":
		if m.summaryBack != nil {
			m.restoreSummary()
			return nil
		}
		if m.filter != "" {
			m.filter = ""
			m.applyFilter()
		}
	}
	return nil
}

func (m *Model) handleSummaryKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "E", "O":
		m.summaryBack = nil
		m.summary = false
		m.allConns = true
		m.showConns = true
		m.outboundOnly = true
		m.zoom = false
		m.appScope = false
		m.connSel = 0
		m.connOff = 0
		m.setStatus("outbound connections")
		m.applyFilter()
	case "C":
		m.summaryBack = nil
		m.summary = false
		m.allConns = true
		m.showConns = true
		m.outboundOnly = false
		m.zoom = false
		m.appScope = false
		m.setStatus("all connections")
		m.applyFilter()
	case "c":
		m.summaryBack = nil
		m.summary = false
		m.allConns = false
		m.showConns = false
		m.outboundOnly = false
		m.focus = paneListeners
		m.setStatus("listeners only")
		m.applyFilter()
	case "j", "down":
		m.moveSummary(1)
	case "k", "up":
		m.moveSummary(-1)
	case "g", "home":
		m.selectSummary(0)
	case "G", "end":
		m.selectSummary(len(m.summaryDisplayRows()) - 1)
	case "pgdown":
		m.moveSummary(m.summaryBodyRows())
	case "pgup":
		m.moveSummary(-m.summaryBodyRows())
	case "enter":
		m.drillSummary()
	case "/":
		m.filterMode = true
		m.filter = ""
		m.applyFilter()
	case "r":
		return m.refreshCmd()
	case "D":
		m.rdnsOn = !m.rdnsOn
		if m.rdnsOn {
			m.setStatus("remote hostnames on")
			return m.rdnsCmd()
		}
		m.setStatus("remote hostnames off")
	case "B":
		if !nettop.Supported() {
			return nil
		}
		return m.openBandwidth()
	case "p":
		m.paused = !m.paused
		if m.paused {
			m.setStatus("paused (r refreshes once)")
		} else {
			m.setStatus("resumed")
		}
	case "?":
		m.help = true
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.applyFilter()
		}
	}
	return nil
}

func (m *Model) openBandwidth() tea.Cmd {
	m.bandwidth = true
	m.summary = false
	m.details = false
	m.bandwidthAll = false
	m.bandwidthSort = bandwidthSortTotal
	m.bandwidthOff = 0
	m.bandwidthIdle = 0
	m.bandwidthLive = 0
	m.bandwidthErr = ""
	m.bandwidthAllRows = nil
	m.bandwidthRows = nil
	m.bandwidthPrev = nil
	m.bandwidthPrevAt = time.Time{}
	m.setStatus("process bandwidth (macOS)")
	return m.bandwidthCmd()
}

func (m *Model) handleBandwidthKey(msg tea.KeyPressMsg) tea.Cmd {
	switch key := msg.String(); key {
	case "q":
		return tea.Quit
	case "B", "esc":
		m.bandwidth = false
		m.setStatus("bandwidth view closed")
	case "j", "down":
		m.moveBandwidth(1)
	case "k", "up":
		m.moveBandwidth(-1)
	case "s":
		m.cycleBandwidthSort()
	case "a":
		m.toggleBandwidthAll()
	case "g", "home":
		m.bandwidthOff = 0
		m.clampBandwidth()
	case "G", "end":
		m.moveBandwidth(len(m.bandwidthRows))
	case "pgdown":
		m.moveBandwidth(m.bandwidthBodyRows())
	case "pgup":
		m.moveBandwidth(-m.bandwidthBodyRows())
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

func (m *Model) handleFilterKey(msg tea.KeyPressMsg) {
	switch key := msg.String(); key {
	case "esc":
		m.filterMode = false
		m.filter = ""
		m.applyFilter()
		return
	case "enter":
		m.filterMode = false
		m.applyFilter()
		return
	case "backspace":
		if m.filter != "" {
			r := []rune(m.filter)
			m.filter = string(r[:len(r)-1])
		}
	case "ctrl+u":
		m.filter = ""
	default:
		if text := msg.Key().Text; text != "" {
			m.filter += text
		}
	}
	m.applyFilter()
}

func (m *Model) move(delta int) {
	rows := m.activeRows()
	if len(rows) == 0 {
		return
	}
	sel := m.activeSel() + delta
	if sel < 0 {
		sel = 0
	}
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	m.setActiveSel(sel)
	if m.activePane() == paneListeners {
		m.connSel = 0
		m.connOff = 0
	}
	m.applyFilter()
}

func (m *Model) selectActive(n int) {
	rows := m.activeRows()
	if len(rows) == 0 {
		return
	}
	if n < 0 {
		n = 0
	}
	if n >= len(rows) {
		n = len(rows) - 1
	}
	m.setActiveSel(n)
	if m.activePane() == paneListeners {
		m.connSel = 0
		m.connOff = 0
	}
	m.applyFilter()
}

func (m *Model) matchesListener(b model.Binding) bool {
	if m.filter == "" {
		return true
	}
	hay := fmt.Sprintf("%d %s %s %s %s %s",
		b.Socket.Local.Port,
		b.Socket.Proto,
		b.Socket.Local,
		b.Socket.State,
		processSummary(b),
		noteText(b),
	)
	hay += " " + b.Hint + " " + processSearch(b)
	return containsFold(hay, m.filter)
}

func (m *Model) matchesConnection(b model.Binding) bool {
	if m.filter == "" {
		return true
	}
	hay := fmt.Sprintf("%d %s %s %s %s %s %s",
		b.Socket.Local.Port,
		b.Socket.Proto,
		b.Socket.Local,
		b.Socket.Remote,
		b.Socket.State,
		processSummary(b),
		noteText(b),
	)
	hay += " " + b.Hint + " " + processSearch(b)
	if host := m.hostFor(b.Socket.Remote); host != "" {
		hay += " " + host
	}
	return containsFold(hay, m.filter)
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}
