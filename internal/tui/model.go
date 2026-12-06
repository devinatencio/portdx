//go:build linux || darwin

package tui

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"portdx/internal/model"
	"portdx/internal/rdns"
	"portdx/internal/service"
	"portdx/internal/terminate"
)

type pane uint8

const (
	paneListeners pane = iota
	paneConnections
)

type endpointMeta struct {
	proto model.Proto
	port  uint16
}

type serviceKey struct {
	proto model.Proto
	port  uint16
}

type connChurn struct {
	new    int
	closed int
}

const twoPaneMin = 100

// Model is the Bubble Tea model for the portdx service inspector.
type Model struct {
	opt   Options
	ctx   context.Context
	style theme

	bindings     []model.Binding
	allListeners []model.Binding
	listeners    []model.Binding
	connections  []model.Binding

	filteredListeners   []model.Binding
	filteredConnections []model.Binding

	listenerSel int
	listenerOff int
	connSel     int
	connOff     int
	focus       pane

	filter       string
	filterMode   bool
	help         bool
	details      bool
	confirm      bool
	loading      bool
	showConns    bool
	paused       bool
	zoom         bool
	allConns     bool
	appScope     bool
	outboundOnly bool
	summary      bool
	summaryRows  []endpointSummary
	summarySel   int
	summaryOff   int
	summaryBack  *summaryReturn

	rdnsOn      bool
	rdns        *rdns.Resolver
	rdnsHosts   map[string]string
	rdnsTried   map[string]bool
	rdnsPending map[string]bool

	connSeen map[string]time.Time

	prevConnections map[string]endpointMeta
	churnByPort     map[serviceKey]connChurn
	churnNew        int
	churnClosed     int

	status      string
	statusUntil time.Time

	width, height int
	lastRefresh   time.Time
}

// New builds a model. Run wires it into a Bubble Tea program.
func New(opt Options) *Model {
	if opt.KillTimeout <= 0 {
		opt.KillTimeout = 5 * time.Second
	}
	return &Model{
		opt:         opt,
		ctx:         context.Background(),
		style:       theme{color: opt.Color},
		width:       80,
		height:      24,
		showConns:   opt.Connections,
		appScope:    opt.Connections,
		connSeen:    make(map[string]time.Time),
		churnByPort: make(map[serviceKey]connChurn),
		rdnsOn:      opt.RDNS,
		rdns:        rdns.New(rdns.DefaultTimeout),
		rdnsHosts:   make(map[string]string),
		rdnsTried:   make(map[string]bool),
		rdnsPending: make(map[string]bool),
	}
}

// Run starts the program and blocks until it exits.
func Run(ctx context.Context, opt Options) error {
	m := New(opt)
	m.ctx = ctx
	p := tea.NewProgram(m, tea.WithContext(ctx))
	_, err := p.Run()
	return err
}

// Init loads the first snapshot.
func (m *Model) Init() tea.Cmd {
	m.loading = true
	if tick := m.tickCmd(); tick != nil {
		return tea.Batch(m.fetchCmd(), tick)
	}
	return m.fetchCmd()
}

type bindingsMsg struct {
	bindings []model.Binding
	err      error
}

type rdnsMsg struct {
	ips   []string
	hosts map[string]string
}

type tickMsg time.Time

type killDoneMsg struct {
	port  uint16
	count int
	err   error
}

func (m *Model) fetchCmd() tea.Cmd {
	return func() tea.Msg {
		if m.opt.Fetch == nil {
			return bindingsMsg{err: fmt.Errorf("tui: no fetch function")}
		}
		bindings, err := m.opt.Fetch(m.ctx)
		return bindingsMsg{bindings: bindings, err: err}
	}
}

func (m *Model) startFetch() tea.Cmd {
	m.loading = true
	return m.fetchCmd()
}

func (m *Model) rdnsCmd() tea.Cmd {
	if !m.rdnsOn || m.rdns == nil {
		return nil
	}

	addrs := make([]netip.Addr, 0)
	seen := make(map[string]bool)
	for _, b := range m.bindings {
		addr := b.Socket.Remote
		if addr.Port == 0 || !addr.IP.IsValid() || addr.IP.IsLoopback() {
			continue
		}
		key := addr.IP.String()
		if seen[key] || m.rdnsTried[key] || m.rdnsPending[key] {
			continue
		}
		seen[key] = true
		addrs = append(addrs, addr.IP)
	}
	if len(addrs) == 0 {
		return nil
	}

	ips := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		key := addr.String()
		ips = append(ips, key)
		m.rdnsPending[key] = true
	}
	if len(m.rdnsPending) == len(ips) {
		m.setStatus(fmt.Sprintf("resolving %d remote name(s)...", len(ips)))
	}

	resolver := m.rdns
	ctx := m.ctx
	return func() tea.Msg {
		return rdnsMsg{ips: ips, hosts: resolver.LookupAll(ctx, addrs)}
	}
}

// hostFor returns the cached reverse-DNS name for a remote address when
// reverse-DNS display is enabled.
func (m *Model) hostFor(addr model.Addr) string {
	if !m.rdnsOn {
		return ""
	}
	return m.cachedHostFor(addr)
}

func (m *Model) cachedHostFor(addr model.Addr) string {
	if !addr.IP.IsValid() {
		return ""
	}
	return m.rdnsHosts[addr.IP.String()]
}

func (m *Model) refreshCmd() tea.Cmd {
	if m.loading {
		return nil
	}
	return m.startFetch()
}

func (m *Model) tickCmd() tea.Cmd {
	if m.opt.Refresh <= 0 {
		return nil
	}
	return tea.Tick(m.opt.Refresh, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) killCmd() tea.Cmd {
	b := m.selectedListenerBinding()
	if b == nil || m.activePane() != paneListeners {
		return nil
	}
	if b.Socket.State != model.Listen {
		m.setStatus("kill: only listening sockets can be killed")
		return nil
	}

	targets := terminate.Collect([]model.Binding{*b})
	if len(targets) == 0 {
		msg := "kill: owner is hidden"
		if b.HiddenUser != "" {
			msg += " (" + b.HiddenUser + "-owned socket)"
		}
		if b.HiddenDenied {
			msg += "; run with sudo"
		}
		m.setStatus(msg)
		return nil
	}
	if err := terminate.Check(targets, false); err != nil {
		m.setStatus("kill refused: " + err.Error())
		return nil
	}

	port := b.Socket.Local.Port
	m.setStatus(fmt.Sprintf("sending SIGTERM to %d process(es) on :%d...", len(targets), port))
	return func() tea.Msg {
		err := terminate.Signal(m.ctx, targets, syscall.SIGTERM, m.opt.KillTimeout, false)
		return killDoneMsg{port: port, count: len(targets), err: err}
	}
}

// twoPane reports whether the inspector can show both panes at the current
// terminal width. Narrow terminals and the all-connections view fall back to a
// single pane.
func (m *Model) twoPane() bool {
	if m.allConns {
		return false
	}
	return m.showConns && m.width >= twoPaneMin
}

func (m *Model) activePane() pane {
	if m.allConns {
		return paneConnections
	}
	if m.twoPane() {
		return m.focus
	}
	if m.showConns {
		return paneConnections
	}
	return paneListeners
}

func (m *Model) filterTarget() pane {
	if m.allConns {
		return paneConnections
	}
	if m.twoPane() {
		return m.focus
	}
	return m.activePane()
}

func (m *Model) activeRows() []model.Binding {
	if m.activePane() == paneConnections {
		return m.filteredConnections
	}
	return m.filteredListeners
}

func (m *Model) activeSel() int {
	if m.activePane() == paneConnections {
		return m.connSel
	}
	return m.listenerSel
}

func (m *Model) setActiveSel(n int) {
	if m.activePane() == paneConnections {
		m.connSel = n
		return
	}
	m.listenerSel = n
}

func (m *Model) activeOff() int {
	if m.activePane() == paneConnections {
		return m.connOff
	}
	return m.listenerOff
}

func (m *Model) setActiveOff(n int) {
	if m.activePane() == paneConnections {
		m.connOff = n
		return
	}
	m.listenerOff = n
}

func (m *Model) selectedListenerBinding() *model.Binding {
	if m.listenerSel < 0 || m.listenerSel >= len(m.filteredListeners) {
		return nil
	}
	return &m.filteredListeners[m.listenerSel]
}

func (m *Model) selectedConnBinding() *model.Binding {
	if m.connSel < 0 || m.connSel >= len(m.filteredConnections) {
		return nil
	}
	return &m.filteredConnections[m.connSel]
}

func (m *Model) selectedBinding() *model.Binding {
	if m.activePane() == paneConnections {
		return m.selectedConnBinding()
	}
	return m.selectedListenerBinding()
}

// bodyRows is the number of scrollable rows in the active view.
func (m *Model) bodyRows() int {
	chrome := 6
	if m.twoPane() && !m.zoom {
		chrome = 10
	}
	rows := m.height - chrome
	if rows < 1 {
		return 1
	}
	return rows
}

// rows is the single-pane body height.
func (m *Model) rows() int {
	rows := m.height - 6
	if rows < 1 {
		return 1
	}
	return rows
}

func (m *Model) rebuildBindings() {
	m.allListeners = m.allListeners[:0]
	m.listeners = m.listeners[:0]
	m.connections = m.connections[:0]
	for _, b := range m.bindings {
		if b.Socket.State == model.Listen {
			m.allListeners = append(m.allListeners, b)
			if m.opt.ListenerMatch == nil || m.opt.ListenerMatch(b.Socket.Local.Port) {
				m.listeners = append(m.listeners, b)
			}
			continue
		}
		m.connections = append(m.connections, b)
	}
}

func (m *Model) applyFilter() {
	if m.summary {
		m.clampSummary()
		return
	}
	target := m.filterTarget()

	if target == paneListeners {
		m.filteredListeners = m.filteredListeners[:0]
		for _, b := range m.listeners {
			if m.matchesListener(b) {
				m.filteredListeners = append(m.filteredListeners, b)
			}
		}
	} else {
		m.filteredListeners = append(m.filteredListeners[:0], m.listeners...)
	}

	if m.twoPane() {
		m.filteredConnections = m.connectionsForSelectedListener()
	} else if m.outboundOnly {
		m.filteredConnections = m.outboundConnections()
	} else {
		m.filteredConnections = append(m.filteredConnections[:0], m.connections...)
		sortConnectionsByApp(m.filteredConnections)
	}
	if target == paneConnections {
		m.filteredConnections = filterBindings(m.filteredConnections, m.matchesConnection)
	}

	m.clampActive()
}

func (m *Model) connectionsForSelectedListener() []model.Binding {
	sel := m.selectedListenerBinding()
	if sel == nil {
		return nil
	}
	if m.appScope {
		if app := m.appConnectionsForListener(*sel); len(app) > 0 {
			return app
		}
	}
	return m.localConnectionsForListener(*sel)
}

func (m *Model) localConnectionsForListener(sel model.Binding) []model.Binding {
	out := make([]model.Binding, 0, len(m.connections))
	for _, b := range m.connections {
		if b.Socket.Proto == sel.Socket.Proto && b.Socket.Local.Port == sel.Socket.Local.Port {
			out = append(out, b)
		}
	}
	sortConnections(out)
	return out
}

// appConnectionsForListener includes outbound/inbound sockets owned by any
// process with the same app/executable name as the selected listener. This is
// what surfaces Spotify's ephemeral internet connections, which are not
// connections *to* its loopback IPC listener.
func (m *Model) appConnectionsForListener(sel model.Binding) []model.Binding {
	names := make(map[string]bool)
	for _, p := range sel.Processes {
		if name := p.DisplayName(); name != "" {
			names[name] = true
		}
	}
	if len(names) == 0 {
		return nil
	}

	out := make([]model.Binding, 0, len(m.connections))
	for _, b := range m.connections {
		for _, p := range b.Processes {
			if names[p.DisplayName()] {
				out = append(out, b)
				break
			}
		}
	}
	sortAppConnections(out)
	return out
}

func (m *Model) appCount(b model.Binding) int {
	return len(m.appConnectionsForListener(b))
}

type remoteClass uint8

const (
	remoteExternal remoteClass = iota
	remoteLAN
	remoteLoopback
	remoteUnknown
)

func classifyRemote(a model.Addr) remoteClass {
	if !a.IP.IsValid() {
		return remoteUnknown
	}
	ip := a.IP
	if ip.Is4In6() {
		ip = ip.Unmap()
	}
	switch {
	case ip.IsUnspecified():
		return remoteUnknown
	case ip.IsLoopback():
		return remoteLoopback
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return remoteLAN
	default:
		return remoteExternal
	}
}

// sortAppConnections puts internet peers first, then LAN, then loopback.
func sortAppConnections(rows []model.Binding) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].Socket, rows[j].Socket
		ca, cb := classifyRemote(a.Remote), classifyRemote(b.Remote)
		if ca != cb {
			return ca < cb
		}
		ra, rb := stateRank(a.State), stateRank(b.State)
		if ra != rb {
			return ra < rb
		}
		as, bs := a.Remote.String(), b.Remote.String()
		if as != bs {
			return as < bs
		}
		return a.Local.String() < b.Local.String()
	})
}

// outboundConnections returns client-side sockets with a peer and no local
// listener. Accepted server-side sockets always have a listener on their local
// port, so they are excluded. TIME_WAIT/CLOSE draining sockets are skipped.
func (m *Model) outboundConnections() []model.Binding {
	listeners := make(map[serviceKey]bool, len(m.allListeners))
	for _, b := range m.allListeners {
		listeners[serviceKey{proto: b.Socket.Proto, port: b.Socket.Local.Port}] = true
	}

	out := make([]model.Binding, 0, len(m.connections))
	for _, b := range m.connections {
		if b.Socket.Remote.Port == 0 {
			continue
		}
		switch b.Socket.State {
		case model.TimeWait, model.Close:
			continue
		}
		if listeners[serviceKey{proto: b.Socket.Proto, port: b.Socket.Local.Port}] {
			continue
		}
		out = append(out, b)
	}
	sortOutboundConnections(out)
	return out
}

// sortOutboundConnections orders external → LAN → loopback globally, then
// groups by app within each scope.
func sortOutboundConnections(rows []model.Binding) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		ca, cb := classifyRemote(a.Socket.Remote), classifyRemote(b.Socket.Remote)
		if ca != cb {
			return ca < cb
		}
		ai, aj := firstProcessName(a), firstProcessName(b)
		if ai != aj {
			return ai < aj
		}
		ra, rb := stateRank(a.Socket.State), stateRank(b.Socket.State)
		if ra != rb {
			return ra < rb
		}
		as, bs := a.Socket.Remote.String(), b.Socket.Remote.String()
		if as != bs {
			return as < bs
		}
		return a.Socket.Local.String() < b.Socket.Local.String()
	})
}

// sortConnectionsByApp groups all-connection views by app/process, then
// external → LAN → loopback within each app.
func sortConnectionsByApp(rows []model.Binding) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		ai, aj := firstProcessName(a), firstProcessName(b)
		if ai != aj {
			return ai < aj
		}
		ca, cb := classifyRemote(a.Socket.Remote), classifyRemote(b.Socket.Remote)
		if ca != cb {
			return ca < cb
		}
		ra, rb := stateRank(a.Socket.State), stateRank(b.Socket.State)
		if ra != rb {
			return ra < rb
		}
		as, bs := a.Socket.Remote.String(), b.Socket.Remote.String()
		if as != bs {
			return as < bs
		}
		return a.Socket.Local.String() < b.Socket.Local.String()
	})
}

func firstProcessName(b model.Binding) string {
	if len(b.Processes) > 0 {
		if name := b.Processes[0].DisplayName(); name != "" {
			return name
		}
	}
	return "~hidden"
}

type endpointSummary struct {
	Remote  model.Addr
	Host    string
	Service string
	Conns   int
	Apps    []string
}

type summaryReturn struct {
	filter string
	remote string
	off    int
}

func (m *Model) enterSummary() {
	m.summaryBack = nil
	m.summary = true
	m.showConns = true
	m.allConns = true
	m.outboundOnly = false
	m.zoom = false
	m.appScope = false
	m.summarySel = 0
	m.summaryOff = 0
	m.buildSummary()
	m.setStatus("external endpoints")
}

func (m *Model) drillSummary() {
	s := m.selectedSummary()
	if s == nil {
		return
	}
	m.summaryBack = &summaryReturn{
		filter: m.filter,
		remote: s.Remote.String(),
		off:    m.summaryOff,
	}
	m.summary = false
	m.allConns = true
	m.showConns = true
	m.outboundOnly = true
	m.zoom = false
	m.appScope = false
	m.connSel = 0
	m.connOff = 0
	m.filter = s.Remote.String()
	m.setStatus("outbound: " + s.Remote.String() + " (E/Esc back)")
	m.applyFilter()
}

func (m *Model) restoreSummary() {
	back := m.summaryBack
	if back == nil {
		return
	}
	m.summaryBack = nil
	m.summary = true
	m.showConns = true
	m.allConns = true
	m.outboundOnly = false
	m.zoom = false
	m.appScope = false
	m.filter = back.filter
	m.filterMode = false
	m.buildSummary()

	m.summarySel = 0
	for i, s := range m.summaryDisplayRows() {
		if s.Remote.String() == back.remote {
			m.summarySel = i
			break
		}
	}
	m.summaryOff = back.off
	m.clampSummary()
	m.setStatus("external endpoints")
}

func (s *endpointSummary) addApp(name string) {
	if name == "" {
		return
	}
	for _, app := range s.Apps {
		if app == name {
			return
		}
	}
	s.Apps = append(s.Apps, name)
}

// buildSummary aggregates outbound external endpoints by IP:port.
func (m *Model) buildSummary() {
	byKey := make(map[string]*endpointSummary)
	for _, b := range m.outboundConnections() {
		if classifyRemote(b.Socket.Remote) != remoteExternal {
			continue
		}
		key := b.Socket.Remote.String()
		s := byKey[key]
		if s == nil {
			s = &endpointSummary{
				Remote:  b.Socket.Remote,
				Host:    m.cachedHostFor(b.Socket.Remote),
				Service: serviceName(b.Socket.Remote.Port),
			}
			byKey[key] = s
		}
		s.Conns++
		for _, p := range b.Processes {
			s.addApp(p.DisplayName())
		}
	}

	rows := make([]endpointSummary, 0, len(byKey))
	for _, s := range byKey {
		sort.Strings(s.Apps)
		rows = append(rows, *s)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Conns != rows[j].Conns {
			return rows[i].Conns > rows[j].Conns
		}
		return rows[i].Remote.String() < rows[j].Remote.String()
	})
	m.summaryRows = rows
	m.clampSummary()
}

func (m *Model) summaryDisplayRows() []endpointSummary {
	if m.filter == "" {
		return m.summaryRows
	}
	out := make([]endpointSummary, 0, len(m.summaryRows))
	for _, s := range m.summaryRows {
		if m.summaryMatches(s) {
			out = append(out, s)
		}
	}
	return out
}

func (m *Model) summaryMatches(s endpointSummary) bool {
	hay := s.Remote.String() + " " + s.Service + " " + strings.Join(s.Apps, " ") + " " + strconv.Itoa(s.Conns)
	if m.rdnsOn {
		hay += " " + s.Host
	}
	return containsFold(hay, m.filter)
}

func (m *Model) selectedSummary() *endpointSummary {
	rows := m.summaryDisplayRows()
	if m.summarySel < 0 || m.summarySel >= len(rows) {
		return nil
	}
	s := rows[m.summarySel]
	return &s
}

func (m *Model) summaryBodyRows() int {
	rows := m.height - 6
	if rows < 1 {
		return 1
	}
	return rows
}

func (m *Model) clampSummary() {
	rows := m.summaryDisplayRows()
	if len(rows) == 0 {
		m.summarySel = 0
		m.summaryOff = 0
		return
	}
	if m.summarySel >= len(rows) {
		m.summarySel = len(rows) - 1
	}
	if m.summarySel < 0 {
		m.summarySel = 0
	}
	body := m.summaryBodyRows()
	if m.summarySel < m.summaryOff {
		m.summaryOff = m.summarySel
	}
	if m.summarySel >= m.summaryOff+body {
		m.summaryOff = m.summarySel - body + 1
	}
	if m.summaryOff < 0 {
		m.summaryOff = 0
	}
	max := len(rows) - body
	if max < 0 {
		max = 0
	}
	if m.summaryOff > max {
		m.summaryOff = max
	}
}

func (m *Model) moveSummary(delta int) {
	if len(m.summaryDisplayRows()) == 0 {
		return
	}
	m.summarySel += delta
	m.clampSummary()
}

func (m *Model) selectSummary(n int) {
	rows := m.summaryDisplayRows()
	if len(rows) == 0 {
		return
	}
	if n < 0 {
		n = 0
	}
	if n >= len(rows) {
		n = len(rows) - 1
	}
	m.summarySel = n
	m.clampSummary()
}

func serviceName(port uint16) string {
	return service.Name(port)
}

func filterBindings(rows []model.Binding, keep func(model.Binding) bool) []model.Binding {
	out := make([]model.Binding, 0, len(rows))
	for _, b := range rows {
		if keep(b) {
			out = append(out, b)
		}
	}
	return out
}

func sortConnections(rows []model.Binding) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].Socket, rows[j].Socket
		ra, rb := stateRank(a.State), stateRank(b.State)
		if ra != rb {
			return ra < rb
		}
		as, bs := a.Remote.String(), b.Remote.String()
		if as != bs {
			return as < bs
		}
		return a.Local.String() < b.Local.String()
	})
}

func stateRank(s model.State) int {
	switch s {
	case model.Established:
		return 0
	case model.CloseWait:
		return 1
	case model.TimeWait:
		return 2
	default:
		return 3
	}
}

func (m *Model) clampActive() {
	rows := m.activeRows()
	if len(rows) == 0 {
		m.setActiveSel(0)
		m.setActiveOff(0)
		return
	}
	sel := m.activeSel()
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	if sel < 0 {
		sel = 0
	}
	m.setActiveSel(sel)
	m.clampActiveOff()
}

func (m *Model) clampActiveOff() {
	rows := m.bodyRows()
	sel := m.activeSel()
	off := m.activeOff()
	if off < 0 {
		off = 0
	}
	if sel < off {
		off = sel
	}
	if sel >= off+rows {
		off = sel - rows + 1
	}
	max := len(m.activeRows()) - rows
	if max < 0 {
		max = 0
	}
	if off > max {
		off = max
	}
	m.setActiveOff(off)
}

func (m *Model) trackConnections() {
	seen := make(map[string]time.Time, len(m.connections))
	current := make(map[string]endpointMeta, len(m.connections))
	now := time.Now()
	for _, b := range m.connections {
		k := endpointKey(b)
		if t, ok := m.connSeen[k]; ok {
			seen[k] = t
		} else {
			seen[k] = now
		}
		current[k] = endpointMeta{proto: b.Socket.Proto, port: b.Socket.Local.Port}
	}

	byPort := make(map[serviceKey]connChurn)
	newN, closedN := 0, 0
	if m.prevConnections != nil {
		for k, meta := range current {
			if _, ok := m.prevConnections[k]; ok {
				continue
			}
			newN++
			key := serviceKey{proto: meta.proto, port: meta.port}
			c := byPort[key]
			c.new++
			byPort[key] = c
		}
		for k, meta := range m.prevConnections {
			if _, ok := current[k]; ok {
				continue
			}
			closedN++
			key := serviceKey{proto: meta.proto, port: meta.port}
			c := byPort[key]
			c.closed++
			byPort[key] = c
		}
	}

	m.churnNew, m.churnClosed = newN, closedN
	m.churnByPort = byPort
	m.prevConnections = current
	m.connSeen = seen
}

func (m *Model) seenFor(b model.Binding) (time.Duration, bool) {
	t, ok := m.connSeen[endpointKey(b)]
	if !ok {
		return 0, false
	}
	return time.Since(t), true
}

func connectionKey(b model.Binding) string {
	return fmt.Sprintf("%d|%s|%s|%s",
		b.Socket.Proto,
		b.Socket.Local.String(),
		b.Socket.Remote.String(),
		b.Socket.State,
	)
}

func endpointKey(b model.Binding) string {
	return fmt.Sprintf("%d|%s|%s",
		b.Socket.Proto,
		b.Socket.Local.String(),
		b.Socket.Remote.String(),
	)
}

func (m *Model) churnForListener(b model.Binding) (newN, closedN int) {
	c := m.churnByPort[serviceKey{proto: b.Socket.Proto, port: b.Socket.Local.Port}]
	return c.new, c.closed
}

func churnText(newN, closedN int) string {
	if newN == 0 && closedN == 0 {
		return ""
	}
	return fmt.Sprintf("+%d/-%d", newN, closedN)
}

// peerSummary groups connections by remote IP and returns the busiest peers.
func peerSummary(rows []model.Binding, max int) string {
	counts := make(map[string]int)
	for _, b := range rows {
		if b.Socket.Remote.Port == 0 {
			continue
		}
		ip := b.Socket.Remote.IP.String()
		if ip == "" {
			continue
		}
		counts[ip]++
	}
	if len(counts) == 0 {
		return ""
	}

	type peer struct {
		ip string
		n  int
	}
	peers := make([]peer, 0, len(counts))
	for ip, n := range counts {
		peers = append(peers, peer{ip: ip, n: n})
	}
	sort.SliceStable(peers, func(i, j int) bool {
		if peers[i].n != peers[j].n {
			return peers[i].n > peers[j].n
		}
		return peers[i].ip < peers[j].ip
	})

	if max <= 0 {
		max = 3
	}
	more := 0
	if len(peers) > max {
		more = len(peers) - max
		peers = peers[:max]
	}

	parts := make([]string, 0, len(peers)+1)
	for _, p := range peers {
		parts = append(parts, fmt.Sprintf("%s x%d", p.ip, p.n))
	}
	if more > 0 {
		parts = append(parts, fmt.Sprintf("+%d more", more))
	}
	return strings.Join(parts, " · ")
}

func listenerKey(b model.Binding) string {
	return fmt.Sprintf("%d|%d", b.Socket.Proto, b.Socket.Local.Port)
}

func (m *Model) setStatus(s string) {
	m.status = s
	m.statusUntil = time.Now().Add(4 * time.Second)
}

func (m *Model) currentStatus() string {
	if m.status != "" && !m.statusUntil.IsZero() && time.Now().After(m.statusUntil) {
		m.status = ""
	}
	return m.status
}

func pidText(b model.Binding) string {
	if len(b.Processes) == 0 {
		return "-"
	}
	return strconv.Itoa(b.Processes[0].PID)
}
