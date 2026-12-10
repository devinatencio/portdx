//go:build linux || darwin

package tui

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"portdx/internal/model"
	"portdx/internal/netrate"
	"portdx/internal/nettop"
)

func testBinding(port uint16, proto model.Proto, pid int, cmd, user string) model.Binding {
	return model.Binding{
		Socket: model.Socket{
			Proto:  proto,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("0.0.0.0"), Port: port},
			State:  model.Listen,
		},
		Processes: []model.Process{{PID: pid, UID: 501, User: user, Cmd: cmd}},
		GroupSize: 1,
	}
}

func testConnection(localPort uint16, remote string, state model.State, pid int, cmd, user string) model.Binding {
	addr, err := netip.ParseAddrPort(remote)
	if err != nil {
		panic(err)
	}
	return model.Binding{
		Socket: model.Socket{
			Proto:  model.TCP,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("127.0.0.1"), Port: localPort},
			Remote: model.Addr{IP: addr.Addr(), Port: addr.Port()},
			State:  state,
		},
		Processes: []model.Process{{PID: pid, UID: 501, User: user, Cmd: cmd}},
	}
}

func testModel(bindings ...model.Binding) *Model {
	m := New(Options{Title: "all ports"})
	m.width, m.height = 240, 24
	m.bindings = bindings
	m.rebuildBindings()
	m.applyFilter()
	return m
}

func key(text string) tea.KeyPressMsg {
	r := []rune(text)
	return tea.KeyPressMsg{Code: r[0], Text: text}
}

func special(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func TestFilterByPortAndCommand(t *testing.T) {
	m := testModel(
		testBinding(3000, model.TCP, 1, "node vite", "dev"),
		testBinding(5432, model.TCP, 2, "postgres", "dev"),
	)

	m.filter = "5432"
	m.applyFilter()
	if len(m.activeRows()) != 1 || m.activeRows()[0].Socket.Local.Port != 5432 {
		t.Fatalf("filter by port: got %d rows", len(m.activeRows()))
	}

	m.filter = "postgres"
	m.applyFilter()
	if len(m.activeRows()) != 1 || m.activeRows()[0].Processes[0].PID != 2 {
		t.Fatalf("filter by command: got %d rows", len(m.activeRows()))
	}
}

func TestFilterMatchesHint(t *testing.T) {
	b := testBinding(8080, model.TCP, 1, "docker-proxy", "root")
	b.Hint = "forwarded by docker-proxy to 172.17.0.2:80"
	m := testModel(b)
	m.filter = "docker"
	m.applyFilter()
	if len(m.activeRows()) != 1 {
		t.Fatalf("hint filter: got %d rows", len(m.activeRows()))
	}
}

func TestNavigation(t *testing.T) {
	m := testModel(
		testBinding(1, model.TCP, 1, "a", "dev"),
		testBinding(2, model.TCP, 2, "b", "dev"),
		testBinding(3, model.TCP, 3, "c", "dev"),
	)

	m.handleKey(key("j"))
	if m.activeSel() != 1 {
		t.Fatalf("j: selected = %d, want 1", m.activeSel())
	}
	m.handleKey(special(tea.KeyDown))
	if m.activeSel() != 2 {
		t.Fatalf("down: selected = %d, want 2", m.activeSel())
	}
	m.handleKey(key("k"))
	if m.activeSel() != 1 {
		t.Fatalf("k: selected = %d, want 1", m.activeSel())
	}
	m.handleKey(key("G"))
	if m.activeSel() != 2 {
		t.Fatalf("G: selected = %d, want 2", m.activeSel())
	}
	m.handleKey(key("g"))
	if m.activeSel() != 0 {
		t.Fatalf("g: selected = %d, want 0", m.activeSel())
	}
}

func TestFilterInput(t *testing.T) {
	m := testModel(
		testBinding(3000, model.TCP, 1, "node vite", "dev"),
		testBinding(5432, model.TCP, 2, "postgres", "dev"),
	)

	m.handleKey(key("/"))
	if !m.filterMode {
		t.Fatal("filterMode = false after /")
	}
	for _, ch := range []string{"5", "4", "3", "2"} {
		m.handleKey(key(ch))
	}
	if m.filter != "5432" {
		t.Fatalf("filter = %q, want 5432", m.filter)
	}
	if len(m.activeRows()) != 1 {
		t.Fatalf("rows = %d, want 1", len(m.activeRows()))
	}
	m.handleKey(special(tea.KeyEnter))
	if m.filterMode {
		t.Fatal("still filtering after enter")
	}
}

func TestConfirmKillKey(t *testing.T) {
	m := testModel(testBinding(3000, model.TCP, 999999, "node", "dev"))
	m.handleKey(key("x"))
	if !m.confirm {
		t.Fatal("confirm = false after x")
	}
	if cmd := m.handleKey(key("y")); cmd == nil {
		t.Fatal("y returned no kill command")
	}
	if !strings.Contains(m.status, "SIGTERM") {
		t.Errorf("status = %q, want SIGTERM message", m.status)
	}
}

func TestCancelKillKey(t *testing.T) {
	m := testModel(testBinding(3000, model.TCP, 999999, "node", "dev"))
	m.confirm = true
	m.handleKey(key("n"))
	if m.confirm {
		t.Fatal("confirm = true after n")
	}
	if !strings.Contains(m.status, "cancelled") {
		t.Errorf("status = %q, want cancelled", m.status)
	}
}

func TestHelpToggle(t *testing.T) {
	m := testModel()
	m.handleKey(key("?"))
	if !m.help {
		t.Fatal("help = false after ?")
	}
	if !strings.Contains(m.View().Content, "portdx help") {
		t.Errorf("view missing help:\n%s", m.View().Content)
	}
	m.handleKey(key("?"))
	if m.help {
		t.Fatal("help = true after second ?")
	}
}

func TestDetailsToggle(t *testing.T) {
	m := testModel(testBinding(3000, model.TCP, 1, "node server.js", "dev"))
	m.handleKey(special(tea.KeyEnter))
	if !m.details {
		t.Fatal("details = false after enter")
	}
	out := m.View().Content
	for _, want := range []string{"Details", "┌", "└", "enter/esc close"} {
		if !strings.Contains(out, want) {
			t.Errorf("details popup missing %q:\n%s", want, out)
		}
	}
	m.handleKey(special(tea.KeyEscape))
	if m.details {
		t.Fatal("details = true after esc")
	}
	if m.detailsOff != 0 {
		t.Errorf("detailsOff = %d after close, want 0", m.detailsOff)
	}
}

func TestDetailsScroll(t *testing.T) {
	b := testBinding(3000, model.TCP, 1, "node server.js", "dev")
	b.Processes[0].Cmd = strings.Repeat("x", 2000)
	m := testModel(b)
	m.width, m.height = 80, 24
	m.handleKey(special(tea.KeyEnter))

	out := m.View().Content
	if !strings.Contains(out, "j/k scroll") {
		t.Errorf("long details missing scroll hint:\n%s", out)
	}
	m.handleKey(key("j"))
	if m.detailsOff != 1 {
		t.Errorf("detailsOff = %d after j, want 1", m.detailsOff)
	}
	m.handleKey(key("G"))
	if m.detailsOff < 100 {
		t.Errorf("detailsOff = %d after G, want large", m.detailsOff)
	}
	m.handleKey(key("g"))
	if m.detailsOff != 0 {
		t.Errorf("detailsOff = %d after g, want 0", m.detailsOff)
	}
	m.handleKey(key("j"))
	m.handleKey(key("k"))
	if m.detailsOff != 0 {
		t.Errorf("detailsOff = %d after j/k, want 0", m.detailsOff)
	}
}

func TestRenderTable(t *testing.T) {
	b := testBinding(8080, model.TCP, 123, "node server.js", "dev")
	b.DualStack = true
	b.ReusePort = true
	b.GroupSize = 3
	b.Hint = "forwarded by docker-proxy to 172.17.0.2:80"

	m := testModel(b)
	out := m.View().Content
	for _, want := range []string{"PORT", "8080", "node", "dual-stack", "reuseport x3", "docker-proxy"} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q:\n%s", want, out)
		}
	}
}

func TestUpdateBindings(t *testing.T) {
	m := New(Options{Title: "all ports"})
	m.loading = true
	_, _ = m.Update(bindingsMsg{bindings: []model.Binding{
		testBinding(8080, model.TCP, 1, "node", "dev"),
	}})
	if m.loading {
		t.Error("loading = true after bindings message")
	}
	if len(m.activeRows()) != 1 || m.activeRows()[0].Socket.Local.Port != 8080 {
		t.Fatalf("rows = %d, want 1", len(m.activeRows()))
	}
	if m.lastRefresh.IsZero() {
		t.Error("lastRefresh is zero")
	}
}

func TestWindowSize(t *testing.T) {
	m := New(Options{Title: "all ports"})
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.width != 100 || m.height != 30 {
		t.Errorf("size = %dx%d, want 100x30", m.width, m.height)
	}
}

func TestPasteIntoFilter(t *testing.T) {
	m := testModel(testBinding(4569, model.TCP, 1, "python", "dev"))
	m.filterMode = true
	_, _ = m.Update(tea.PasteMsg{Content: "4569"})
	if m.filter != "4569" {
		t.Errorf("filter = %q, want 4569", m.filter)
	}
	if len(m.activeRows()) != 1 {
		t.Errorf("rows = %d, want 1", len(m.activeRows()))
	}
}

func TestTickSchedulesRefresh(t *testing.T) {
	m := testModel(testBinding(3000, model.TCP, 1, "node", "dev"))
	m.opt.Refresh = time.Second
	m.loading = false
	_, cmd := m.Update(tickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("tick returned no command")
	}
	if !m.loading {
		t.Error("loading = false after tick")
	}
}

func TestPauseStopsFetch(t *testing.T) {
	m := testModel(testBinding(8080, model.TCP, 1, "node", "dev"))
	m.opt.Refresh = time.Second
	m.handleKey(key("p"))
	if !m.paused {
		t.Fatal("paused = false after p")
	}
	m.loading = false
	_, cmd := m.Update(tickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("paused tick should still reschedule itself")
	}
	if m.loading {
		t.Error("paused tick started a fetch")
	}
}

func TestLayout(t *testing.T) {
	small := layoutFor(80, false)
	if small.showUser || small.showAge || small.showNotes {
		t.Errorf("80 cols: user=%v age=%v notes=%v, want all false", small.showUser, small.showAge, small.showNotes)
	}
	if small.procWidth <= 0 {
		t.Errorf("80 cols: procWidth = %d", small.procWidth)
	}

	large := layoutFor(160, false)
	if !large.showUser || !large.showAge || !large.showNotes {
		t.Errorf("160 cols: user=%v age=%v notes=%v, want all true", large.showUser, large.showAge, large.showNotes)
	}

	conns := layoutFor(120, true)
	if !conns.connections {
		t.Error("connections layout flag = false")
	}
	if conns.procWidth <= 0 {
		t.Errorf("connections procWidth = %d", conns.procWidth)
	}
	if conns.localWidth <= 17 || conns.remoteWidth <= 17 {
		t.Errorf("120 cols: local=%d remote=%d, want room for full IPv4 addrs", conns.localWidth, conns.remoteWidth)
	}
	if !conns.showSeen {
		t.Error("120 cols: connections layout should show SEEN")
	}
	if conns.showAge {
		t.Error("connections layout should not show process AGE")
	}

	narrow := layoutFor(90, true)
	if narrow.showSeen {
		t.Error("90 cols: connections layout should hide SEEN")
	}

	wide := layoutFor(200, true)
	if wide.localWidth < 47 || wide.remoteWidth < 47 {
		t.Errorf("200 cols: local=%d remote=%d, want full IPv6 addrs", wide.localWidth, wide.remoteWidth)
	}
}

func TestListenerAgeRightAligned(t *testing.T) {
	m := testModel()
	m.width = 120

	short := testBinding(8080, model.TCP, 1, "short", "dev")
	short.Processes[0].Start = time.Now().Add(-3 * time.Minute)
	long := testBinding(8081, model.TCP, 2, "long", "dev")
	long.Processes[0].Start = time.Now().Add(-(18*24 + 16) * time.Hour)

	shortLine := m.rowLine(0, short, 120, false)
	longLine := m.rowLine(1, long, 120, false)

	shortAt := strings.Index(shortLine, "3m")
	longAt := strings.Index(longLine, "18d16h")
	if shortAt < 0 || longAt < 0 {
		t.Fatalf("AGE values missing:\n%q\n%q", shortLine, longLine)
	}
	shortEnd := shortAt + len("3m")
	longEnd := longAt + len("18d16h")
	if shortEnd != longEnd {
		t.Fatalf("AGE values not right-aligned: 3m ends at %d, 18d16h ends at %d", shortEnd, longEnd)
	}
}

func TestListenerConnsRightAligned(t *testing.T) {
	m := testModel()
	m.width = 120

	short := testBinding(8080, model.TCP, 1, "short", "dev")
	short.Conns = 12
	long := testBinding(8081, model.TCP, 2, "long", "dev")
	long.Conns = 345

	shortLine := m.rowLine(0, short, 120, false)
	longLine := m.rowLine(1, long, 120, false)

	shortAt := strings.Index(shortLine, "12")
	longAt := strings.Index(longLine, "345")
	if shortAt < 0 || longAt < 0 {
		t.Fatalf("CONNS values missing:\n%q\n%q", shortLine, longLine)
	}
	shortEnd := shortAt + len("12")
	longEnd := longAt + len("345")
	if shortEnd != longEnd {
		t.Fatalf("CONNS values not right-aligned: 12 ends at %d, 345 ends at %d", shortEnd, longEnd)
	}
}

func TestLayoutUsesActualAddressWidths(t *testing.T) {
	m := testModel(
		testConnection(50001, "8.8.8.8:443", model.Established, 1, "node", "dev"),
		testConnection(50002, "9.9.9.9:443", model.Established, 1, "node", "dev"),
	)
	m.allConns = true
	m.applyFilter()

	l := m.tableLayout(200, true)
	if l.localWidth != textWidth("127.0.0.1:50001") {
		t.Errorf("localWidth = %d, want actual width %d", l.localWidth, textWidth("127.0.0.1:50001"))
	}
	if l.remoteWidth != textWidth("8.8.8.8:443") {
		t.Errorf("remoteWidth = %d, want actual width %d", l.remoteWidth, textWidth("8.8.8.8:443"))
	}
	if l.procWidth != 40 {
		t.Errorf("procWidth = %d, want the 40-column cap", l.procWidth)
	}
}

func TestApplyBandwidth(t *testing.T) {
	m := testModel()
	now := time.Now()
	m.applyBandwidth([]nettop.Process{
		{Name: "Spotify", PID: 100, RXBytes: 1000, TXBytes: 500},
		{Name: "Idle", PID: 200},
	}, now)

	if len(m.bandwidthRows) != 1 {
		t.Fatalf("rows = %d, want 1 (idle filtered)", len(m.bandwidthRows))
	}
	if m.bandwidthRows[0].RXTotal != 1000 || m.bandwidthRows[0].TXTotal != 500 {
		t.Errorf("totals = %+v", m.bandwidthRows[0])
	}
	if m.bandwidthIdle != 1 {
		t.Errorf("idle = %d, want 1", m.bandwidthIdle)
	}

	m.applyBandwidth([]nettop.Process{
		{Name: "Spotify", PID: 100, RXBytes: 3000, TXBytes: 1500},
		{Name: "Idle", PID: 200},
	}, now.Add(time.Second))
	if m.bandwidthRows[0].RXRate != 2000 || m.bandwidthRows[0].TXRate != 1000 {
		t.Errorf("rates = %.0f/%.0f, want 2000/1000", m.bandwidthRows[0].RXRate, m.bandwidthRows[0].TXRate)
	}
}

func TestBandwidthSortAndShowAll(t *testing.T) {
	m := testModel()
	now := time.Now()
	m.applyBandwidth([]nettop.Process{
		{Name: "A", PID: 1, RXBytes: 10000},
		{Name: "B", PID: 2, RXBytes: 1000},
		{Name: "Idle", PID: 3},
	}, now)
	if len(m.bandwidthRows) != 2 || m.bandwidthRows[0].Name != "A" {
		t.Fatalf("default total sort = %+v, want A first", m.bandwidthRows)
	}

	m.applyBandwidth([]nettop.Process{
		{Name: "A", PID: 1, RXBytes: 11000},
		{Name: "B", PID: 2, RXBytes: 7000},
		{Name: "Idle", PID: 3},
	}, now.Add(time.Second))
	m.bandwidthSort = bandwidthSortLive
	m.rebuildBandwidthRows()
	if len(m.bandwidthRows) != 2 || m.bandwidthRows[0].Name != "B" {
		t.Errorf("live sort = %+v, want B first", m.bandwidthRows)
	}
	if m.bandwidthLive != 2 {
		t.Errorf("live count = %d, want 2", m.bandwidthLive)
	}

	m.toggleBandwidthAll()
	if len(m.bandwidthRows) != 3 {
		t.Errorf("all rows = %d, want 3", len(m.bandwidthRows))
	}
	if m.bandwidthIdle != 0 {
		t.Errorf("idle hidden = %d, want 0 when all shown", m.bandwidthIdle)
	}
}

func TestBandwidthPageRendering(t *testing.T) {
	m := testModel()
	m.width, m.height = 200, 24
	m.bandwidth = true
	m.bandwidthRows = []bandwidthRow{
		{
			Name:    "Spotify",
			PID:     17821,
			RXRate:  1_000_000,
			TXRate:  125_000,
			RXTotal: 2_000_000_000,
			TXTotal: 500_000_000,
		},
		{
			Name:    "mDNSResponder",
			PID:     537,
			RXTotal: 2_400_000_000,
			TXTotal: 1_200_000_000,
		},
	}

	out := m.View().Content
	for _, want := range []string{"process bandwidth", "● Spotify", "○ mDNSResponder", "17821", "AGE", "↓ RATE", "↑ TOTAL"} {
		if !strings.Contains(out, want) {
			t.Errorf("bandwidth page missing %q:\n%s", want, out)
		}
	}
}

func TestBandwidthKeyVisibility(t *testing.T) {
	m := testModel()
	m.width, m.height = 200, 24
	if nettop.Supported() {
		if !strings.Contains(m.footerLine(200, false), "B bandwidth") {
			t.Errorf("footer missing B on supported platform:\n%s", m.footerLine(200, false))
		}
		if !strings.Contains(m.renderHelp(200, 40), "process bandwidth") {
			t.Error("help missing process bandwidth on supported platform")
		}
	} else {
		if strings.Contains(m.footerLine(200, false), "B bandwidth") {
			t.Errorf("footer shows B on unsupported platform:\n%s", m.footerLine(200, false))
		}
		if strings.Contains(m.renderHelp(200, 40), "process bandwidth") {
			t.Error("help shows process bandwidth on unsupported platform")
		}
	}
}

func TestFormatBitRate(t *testing.T) {
	for _, tt := range []struct {
		bytesPerSecond float64
		want           string
	}{
		{0, "0 b/s"},
		{1000, "8 Kb/s"},
		{125_000, "1.0 Mb/s"},
		{1_000_000, "8.0 Mb/s"},
		{125_000_000, "1.0 Gb/s"},
	} {
		if got := formatBitRate(tt.bytesPerSecond); got != tt.want {
			t.Errorf("formatBitRate(%v) = %q, want %q", tt.bytesPerSecond, got, tt.want)
		}
	}
}

func TestSampleNetworkRate(t *testing.T) {
	m := testModel()
	calls := 0
	m.netRead = func() (netrate.Counters, error) {
		calls++
		if calls == 1 {
			return netrate.Counters{RXBytes: 1000, TXBytes: 500}, nil
		}
		return netrate.Counters{RXBytes: 3000, TXBytes: 1500}, nil
	}

	now := time.Now()
	m.sampleNetworkAt(now)
	if m.netReady {
		t.Fatal("rate ready after baseline sample")
	}
	m.sampleNetworkAt(now.Add(time.Second))
	if !m.netReady {
		t.Fatal("rate not ready after second sample")
	}
	if m.netRX != 2000 || m.netTX != 1000 {
		t.Errorf("rates = %.0f/%.0f, want 2000/1000", m.netRX, m.netTX)
	}
	if len(m.netRXHist) != 1 || len(m.netTXHist) != 1 {
		t.Errorf("history lengths = %d/%d, want 1/1", len(m.netRXHist), len(m.netTXHist))
	}
}

func TestSparkline(t *testing.T) {
	got := sparkline([]float64{20, 100}, 2)
	runes := []rune(got)
	if len(runes) != 2 {
		t.Fatalf("sparkline width = %d, want 2", len(runes))
	}
	if runes[0] >= runes[1] {
		t.Errorf("sparkline did not scale to the larger value: %q", got)
	}
	if runes[1] != '█' {
		t.Errorf("peak = %q, want full block", string(runes[1]))
	}

	padded := sparkline([]float64{1, 2, 3}, 10)
	if n := len([]rune(padded)); n != 10 {
		t.Errorf("padded sparkline width = %d, want 10", n)
	}
}

func TestNetRateRendering(t *testing.T) {
	m := testModel()
	m.netReady = true
	m.netRX = 1_000_000
	m.netTX = 125_000

	if got := m.headerLine(240, false); !strings.Contains(got, "host ↓ 8.0 Mb/s  ↑ 1.0 Mb/s") {
		t.Errorf("wide header missing host rate:\n%s", got)
	}
	if got := m.statusLine(80); !strings.Contains(got, "host ↓ 8.0 Mb/s  ↑ 1.0 Mb/s") {
		t.Errorf("narrow status missing host rate:\n%s", got)
	}

	m.netRXHist = []float64{100_000, 500_000, 1_000_000}
	m.netTXHist = []float64{50_000, 75_000, 125_000}
	if got := m.headerLine(240, false); !strings.ContainsAny(got, "▁▂▃▄▅▆▇█") {
		t.Errorf("wide header missing sparkline:\n%s", got)
	}
}

func TestNetRateColors(t *testing.T) {
	th := theme{color: true}
	if got := th.paint(roleRx, "↓"); !strings.Contains(got, ansiCyan) {
		t.Errorf("RX paint = %q, want cyan", got)
	}
	if got := th.paint(roleTx, "↑"); !strings.Contains(got, ansiMagenta) {
		t.Errorf("TX paint = %q, want magenta", got)
	}
}

func TestConnectionsView(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	listener.Conns = 1
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, conn)
	m.width = 90
	m.showConns = true
	m.applyFilter()
	if m.twoPane() {
		t.Fatal("expected single-pane at 90 columns")
	}
	if len(m.activeRows()) != 1 {
		t.Fatalf("connections rows = %d, want 1", len(m.activeRows()))
	}
	out := m.View().Content
	for _, want := range []string{"REMOTE", "10.0.0.5:51234", "ESTABLISHED"} {
		if !strings.Contains(out, want) {
			t.Errorf("connections view missing %q:\n%s", want, out)
		}
	}

	m.showConns = false
	m.applyFilter()
	if !strings.Contains(m.View().Content, "CONNS") {
		t.Error("listeners view missing CONNS column")
	}
}

func TestConnectionsViewShowsSeenNotProcessAge(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	listener.Conns = 1
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node server.js", "dev")
	conn.Processes[0].Start = time.Now().Add(-72 * time.Hour)

	m := testModel(listener, conn)
	m.width = 120
	m.allConns = true
	m.applyFilter()
	m.trackConnections()

	header := m.columnHeader(120, true)
	for _, want := range []string{"STATE", "SEEN", "PID"} {
		if !strings.Contains(header, want) {
			t.Errorf("connections header missing %q: %q", want, header)
		}
	}
	if strings.Contains(header, "AGE") {
		t.Errorf("connections header should not show AGE: %q", header)
	}
	state, seen, pid := strings.Index(header, "STATE"), strings.Index(header, "SEEN"), strings.Index(header, "PID")
	if !(state < seen && seen < pid) {
		t.Errorf("connections header order STATE=%d SEEN=%d PID=%d, want STATE < SEEN < PID: %q", state, seen, pid, header)
	}

	out := m.View().Content
	if !strings.Contains(out, "SEEN") || !strings.Contains(out, "new") {
		t.Errorf("connections view missing SEEN value:\n%s", out)
	}
	if strings.Contains(out, "3d") || strings.Contains(out, "72h") {
		t.Errorf("connections view rendered process age:\n%s", out)
	}
}

func TestTwoPaneInspector(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	listener.Conns = 1
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, conn)
	m.width = 140
	m.height = 30
	m.showConns = true
	m.applyFilter()
	if !m.twoPane() {
		t.Fatal("expected two-pane at 140 columns")
	}

	out := m.View().Content
	for _, want := range []string{"LISTENERS", "REMOTE", "10.0.0.5:51234", "CONNS"} {
		if !strings.Contains(out, want) {
			t.Errorf("two-pane missing %q:\n%s", want, out)
		}
	}

	m.handleKey(special(tea.KeyTab))
	if m.focus != paneConnections || m.activePane() != paneConnections {
		t.Fatalf("focus = %v, active = %v; want connections", m.focus, m.activePane())
	}
	if len(m.activeRows()) != 1 {
		t.Fatalf("active rows = %d, want 1", len(m.activeRows()))
	}
}

func TestToggleConnections(t *testing.T) {
	m := testModel(testBinding(8080, model.TCP, 1, "node", "dev"))
	m.width = 90
	m.showConns = false
	m.applyFilter()
	m.handleKey(key("c"))
	if !m.showConns {
		t.Fatal("showConns = false after c")
	}
	if !strings.Contains(m.status, "connections") {
		t.Errorf("status = %q, want connections", m.status)
	}
	m.handleKey(key("c"))
	if m.showConns {
		t.Fatal("showConns = true after second c")
	}
}

func TestFilterMatchesRemote(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node", "dev")
	m := testModel(listener, conn)
	m.width = 90
	m.showConns = true
	m.filter = "10.0.0.5"
	m.applyFilter()
	if len(m.activeRows()) != 1 {
		t.Fatalf("remote filter rows = %d, want 1", len(m.activeRows()))
	}
}

func TestTwoPaneShowsFullCommand(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "/Applications/Foo.app/Contents/MacOS/Foo --server --port 8080", "dev")
	listener.Conns = 1
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "/Applications/Foo.app/Contents/MacOS/Foo --server --port 8080", "dev")

	m := testModel(listener, conn)
	m.width = 140
	m.height = 30
	m.showConns = true
	m.applyFilter()

	out := m.View().Content
	for _, want := range []string{"LISTENERS", "Foo", "Contents/MacOS/Foo"} {
		if !strings.Contains(out, want) {
			t.Errorf("two-pane command line missing %q:\n%s", want, out)
		}
	}
}

func TestRightCommandWraps(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "/Applications/Foo.app/Contents/MacOS/Foo "+strings.Repeat("--flag ", 30), "dev")
	m := testModel(listener)
	m.showConns = true
	m.applyFilter()

	lines := m.rightCommandLines(60)
	if len(lines) != 2 {
		t.Fatalf("command lines = %d, want 2", len(lines))
	}
	for _, line := range lines {
		if textWidth(line) > 60 {
			t.Errorf("command line too wide (%d): %q", textWidth(line), line)
		}
	}
	if !strings.HasSuffix(lines[1], "...") {
		t.Errorf("truncated command line = %q, want ellipsis", lines[1])
	}
}

func TestZoomFocusedConnections(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	listener.Conns = 1
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, conn)
	m.width = 140
	m.height = 30
	m.showConns = true
	m.applyFilter()

	m.handleKey(special(tea.KeyTab))
	if m.focus != paneConnections {
		t.Fatalf("focus = %v, want connections", m.focus)
	}
	m.handleKey(key("z"))
	if !m.zoom {
		t.Fatal("zoom = false after z")
	}
	out := m.View().Content
	if !strings.Contains(out, "REMOTE") || !strings.Contains(out, "10.0.0.5:51234") {
		t.Errorf("zoomed connections view missing remote:\n%s", out)
	}
	if strings.Contains(out, "LISTENERS") {
		t.Error("zoomed view still rendered the split-pane header")
	}

	m.handleKey(key("z"))
	if m.zoom {
		t.Fatal("zoom = true after second z")
	}
}

func TestAllConnectionsMode(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	listener.Conns = 1
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, conn)
	m.width = 140
	m.height = 30

	m.handleKey(key("C"))
	if !m.allConns {
		t.Fatal("allConns = false after C")
	}
	if m.twoPane() || m.activePane() != paneConnections {
		t.Fatalf("all connections should be single-pane connections; twoPane=%v pane=%v", m.twoPane(), m.activePane())
	}
	if len(m.activeRows()) != 1 {
		t.Fatalf("rows = %d, want 1", len(m.activeRows()))
	}
	out := m.View().Content
	if !strings.Contains(out, "all connections") || !strings.Contains(out, "10.0.0.5:51234") {
		t.Errorf("all-connections view missing content:\n%s", out)
	}

	m.handleKey(key("c"))
	if m.allConns {
		t.Fatal("allConns = true after c")
	}
	if m.activePane() != paneListeners {
		t.Fatalf("pane = %v, want listeners", m.activePane())
	}
}

func TestZoomNeedsInspector(t *testing.T) {
	m := testModel(testBinding(8080, model.TCP, 1, "node", "dev"))
	m.width = 90
	m.showConns = true
	m.applyFilter()
	m.handleKey(key("z"))
	if m.zoom {
		t.Fatal("zoom = true outside the inspector")
	}
	if !strings.Contains(m.status, "inspector only") {
		t.Errorf("status = %q, want inspector-only message", m.status)
	}
}

func TestConnectionsStartAppScoped(t *testing.T) {
	cmd := "/Applications/Studio by Spotify Labs.app/Contents/Resources/studio/node --x"
	listener := testBinding(34567, model.TCP, 19880, cmd, "dev")
	local := testConnection(34567, "127.0.0.1:50600", model.Established, 19867, cmd, "dev")
	external := testConnection(54654, "104.154.127.247:443", model.Established, 17821, cmd, "dev")

	m := testModel(listener, local, external)
	m.width = 140
	m.height = 30
	m.handleKey(key("c"))

	if !m.showConns || !m.appScope {
		t.Fatalf("showConns=%v appScope=%v, want both true", m.showConns, m.appScope)
	}
	if len(m.filteredConnections) != 2 {
		t.Fatalf("app-scoped rows = %d, want 2", len(m.filteredConnections))
	}

	m.handleKey(key("A"))
	if m.appScope {
		t.Fatal("appScope = true after A")
	}
	if len(m.filteredConnections) != 1 {
		t.Fatalf("port-scoped rows = %d, want 1", len(m.filteredConnections))
	}
}

func TestConnectionsOptionStartsAppScoped(t *testing.T) {
	cmd := "/Applications/Foo.app/Contents/MacOS/Foo"
	listener := testBinding(8080, model.TCP, 1, cmd, "dev")
	m := New(Options{Title: "all", Connections: true})
	m.width = 140
	m.height = 30
	m.bindings = []model.Binding{
		listener,
		testConnection(8080, "127.0.0.1:50000", model.Established, 1, cmd, "dev"),
		testConnection(55000, "8.8.8.8:443", model.Established, 1, cmd, "dev"),
	}
	m.rebuildBindings()
	m.applyFilter()

	if !m.appScope {
		t.Fatal("Connections option did not start in app scope")
	}
	if len(m.filteredConnections) != 2 {
		t.Fatalf("rows = %d, want 2", len(m.filteredConnections))
	}
}

func TestAppScopeFallsBackForHiddenOwner(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "", "dev")
	listener.Processes = nil
	local := testConnection(8080, "127.0.0.1:50000", model.Established, 1, "node", "dev")

	m := New(Options{Title: "all", Connections: true})
	m.width = 140
	m.height = 30
	m.bindings = []model.Binding{listener, local}
	m.rebuildBindings()
	m.applyFilter()

	if !m.appScope {
		t.Fatal("appScope = false")
	}
	if len(m.filteredConnections) != 1 {
		t.Fatalf("rows = %d, want port fallback row", len(m.filteredConnections))
	}
}

func TestWideConnectionsShowFullAddresses(t *testing.T) {
	b := testConnection(50000, "[2604:2dc0:101:2::1]:443", model.Established, 1, "curl", "dev")
	b.Socket.Local = model.Addr{IP: netip.MustParseAddr("2604:2dc0:202:1::1"), Port: 50000}

	m := testModel(b)
	out := m.rowLine(0, b, 200, true)
	for _, want := range []string{"[2604:2dc0:202:1::1]:50000", "[2604:2dc0:101:2::1]:443"} {
		if !strings.Contains(out, want) {
			t.Errorf("wide connection row missing %q:\n%s", want, out)
		}
	}
}

func TestHiddenOwnerHint(t *testing.T) {
	b := testBinding(22, model.TCP, 1, "", "root")
	b.Processes = nil
	b.Hidden = true
	b.HiddenUser = "root"
	b.HiddenDenied = true

	m := testModel(b)
	got := m.statusLine(200)
	if !strings.Contains(got, "1 owner(s) hidden · run with sudo") {
		t.Errorf("status line = %q, want hidden-owner hint", got)
	}
}

func TestHiddenOwnerRowShowsSocketUserAndSudo(t *testing.T) {
	b := testBinding(22, model.TCP, 1, "", "root")
	b.Processes = nil
	b.Hidden = true
	b.HiddenUser = "root"
	b.HiddenDenied = true

	m := testModel(b)
	out := m.View().Content
	if !strings.Contains(out, "<hidden: sudo>") {
		t.Errorf("hidden row missing sudo marker:\n%s", out)
	}
	if !strings.Contains(out, "owner hidden (root); run as root") {
		t.Errorf("hidden row missing sudo note:\n%s", out)
	}
	if !strings.Contains(out, "root") {
		t.Errorf("hidden row missing socket owner:\n%s", out)
	}
}

func TestRemoteHostRendering(t *testing.T) {
	conn := testConnection(50000, "104.154.127.247:443", model.Established, 1, "curl", "dev")
	m := testModel(conn)
	m.rdnsOn = true
	m.rdnsHosts["104.154.127.247"] = "peer.example"

	out := m.rowLine(0, conn, 220, true)
	if !strings.Contains(out, "peer.example:443") {
		t.Errorf("connection row missing reverse-DNS name:\n%s", out)
	}
}

func TestRDNSCmdCachesAndDoesNotRepeat(t *testing.T) {
	conn := testConnection(50000, "104.154.127.247:443", model.Established, 1, "curl", "dev")
	m := testModel(conn)
	m.rdnsOn = true

	if cmd := m.rdnsCmd(); cmd == nil {
		t.Fatal("first rdnsCmd = nil")
	}
	if !m.rdnsPending["104.154.127.247"] {
		t.Fatal("remote IP not marked pending")
	}
	if cmd := m.rdnsCmd(); cmd != nil {
		t.Fatal("rdnsCmd issued a duplicate lookup while pending")
	}

	m.Update(rdnsMsg{
		ips:   []string{"104.154.127.247"},
		hosts: map[string]string{"104.154.127.247": "peer.example"},
	})
	if got := m.rdnsHosts["104.154.127.247"]; got != "peer.example" {
		t.Fatalf("cached host = %q, want peer.example", got)
	}
	if !m.rdnsTried["104.154.127.247"] {
		t.Fatal("IP not marked as resolved")
	}
	if cmd := m.rdnsCmd(); cmd != nil {
		t.Fatal("rdnsCmd re-queried a cached IP")
	}
}

func TestRDNSToggle(t *testing.T) {
	conn := testConnection(50000, "104.154.127.247:443", model.Established, 1, "curl", "dev")
	m := testModel(conn)

	if cmd := m.handleKey(key("D")); cmd == nil {
		t.Fatal("D did not start resolving")
	}
	if !m.rdnsOn {
		t.Fatal("D did not enable remote hostnames")
	}
	m.handleKey(key("D"))
	if m.rdnsOn {
		t.Fatal("D did not disable remote hostnames")
	}
}

func TestSummaryShowsRemoteHost(t *testing.T) {
	conn := testConnection(50000, "104.154.127.247:443", model.Established, 1, "curl", "dev")
	m := testModel(conn)
	m.rdnsOn = true
	m.rdnsHosts["104.154.127.247"] = "peer.example"
	m.enterSummary()

	out := m.View().Content
	for _, want := range []string{"HOST", "peer.example"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary missing %q:\n%s", want, out)
		}
	}
}

func TestOutboundClassification(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	accepted := testConnection(8080, "10.0.0.5:50000", model.Established, 1, "node", "dev")
	outbound := testConnection(54666, "35.186.224.36:443", model.Established, 1, "node", "dev")
	local := testConnection(55000, "127.0.0.1:9000", model.Established, 1, "node", "dev")
	draining := testConnection(55001, "1.1.1.1:443", model.TimeWait, 1, "node", "dev")

	m := testModel(listener, accepted, outbound, local, draining)
	got := m.outboundConnections()
	if len(got) != 2 {
		t.Fatalf("outbound rows = %d, want 2", len(got))
	}
	for _, b := range got {
		if b.Socket.Local.Port == 8080 || b.Socket.State == model.TimeWait {
			t.Errorf("unexpected row in outbound set: %s -> %s (%s)", b.Socket.Local, b.Socket.Remote, b.Socket.State)
		}
	}
}

func TestOutboundView(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	accepted := testConnection(8080, "10.0.0.5:50000", model.Established, 1, "node", "dev")
	outbound := testConnection(54666, "35.186.224.36:443", model.Established, 1, "node", "dev")

	m := testModel(listener, accepted, outbound)
	m.width = 140
	m.height = 30
	m.handleKey(key("O"))

	if !m.outboundOnly || !m.allConns {
		t.Fatalf("outboundOnly=%v allConns=%v, want both true", m.outboundOnly, m.allConns)
	}
	if len(m.activeRows()) != 1 {
		t.Fatalf("outbound rows = %d, want 1", len(m.activeRows()))
	}
	out := m.View().Content
	if !strings.Contains(out, "outbound") || !strings.Contains(out, "35.186.224.36:443") {
		t.Errorf("outbound view missing content:\n%s", out)
	}
	if strings.Contains(out, "10.0.0.5:50000") {
		t.Error("outbound view included an accepted connection")
	}

	m.handleKey(key("O"))
	if m.outboundOnly {
		t.Fatal("outboundOnly = true after second O")
	}
	if len(m.activeRows()) != 2 {
		t.Fatalf("all-connections rows = %d, want 2", len(m.activeRows()))
	}
}

func TestOutboundUsesAllListenersWhenFiltered(t *testing.T) {
	m := New(Options{
		Title:         "port 8080",
		ListenerMatch: func(port uint16) bool { return port == 8080 },
	})
	m.width, m.height = 140, 30
	m.bindings = []model.Binding{
		testBinding(8080, model.TCP, 1, "node", "dev"),
		testBinding(9000, model.TCP, 2, "other", "dev"),
		testConnection(9000, "35.186.224.36:443", model.Established, 2, "other", "dev"),
		testConnection(54666, "104.154.127.247:443", model.Established, 2, "other", "dev"),
	}
	m.rebuildBindings()
	m.applyFilter()

	if len(m.listeners) != 1 {
		t.Fatalf("displayed listeners = %d, want 1", len(m.listeners))
	}
	if len(m.allListeners) != 2 {
		t.Fatalf("all listeners = %d, want 2", len(m.allListeners))
	}
	got := m.outboundConnections()
	if len(got) != 1 || got[0].Socket.Local.Port != 54666 {
		t.Fatalf("outbound = %+v, want only the ephemeral 54666 row", got)
	}
}

func TestAppScopeShowsExternal(t *testing.T) {
	cmd := "/Applications/Studio by Spotify Labs.app/Contents/Resources/studio/node --x"
	listener := testBinding(34567, model.TCP, 19880, cmd, "dev")
	local := testConnection(34567, "127.0.0.1:50600", model.Established, 19867, cmd, "dev")
	external := testConnection(54654, "104.154.127.247:4070", model.Established, 17821, cmd, "dev")

	m := testModel(listener, local, external)
	m.width = 140
	m.height = 30
	m.showConns = true
	m.applyFilter()

	if len(m.filteredConnections) != 1 {
		t.Fatalf("port scope rows = %d, want 1", len(m.filteredConnections))
	}
	out := m.View().Content
	if !strings.Contains(out, "local") || !strings.Contains(out, "app") {
		t.Errorf("header missing local/app counts:\n%s", out)
	}

	m.handleKey(key("A"))
	if !m.appScope {
		t.Fatal("appScope = false after A")
	}
	if len(m.filteredConnections) != 2 {
		t.Fatalf("app scope rows = %d, want 2", len(m.filteredConnections))
	}
	out = m.View().Content
	for _, want := range []string{"LOCAL", "104.154.127.247:4070", "ESTABLISHED", "APP"} {
		if !strings.Contains(out, want) {
			t.Errorf("app scope missing %q:\n%s", want, out)
		}
	}
}

func TestAppScopeNeedsInspector(t *testing.T) {
	m := testModel(testBinding(8080, model.TCP, 1, "node", "dev"))
	m.width = 90
	m.showConns = true
	m.applyFilter()
	m.handleKey(key("A"))
	if m.appScope {
		t.Fatal("appScope = true outside the inspector")
	}
	if !strings.Contains(m.status, "inspector only") {
		t.Errorf("status = %q, want inspector-only message", m.status)
	}
}

func TestClassifyRemote(t *testing.T) {
	cases := []struct {
		addr string
		want remoteClass
	}{
		{"127.0.0.1", remoteLoopback},
		{"::1", remoteLoopback},
		{"192.168.1.10", remoteLAN},
		{"10.0.0.5", remoteLAN},
		{"fd00::1", remoteLAN},
		{"8.8.8.8", remoteExternal},
		{"2001:4860:4860::8888", remoteExternal},
	}
	for _, tc := range cases {
		ip := netip.MustParseAddr(tc.addr)
		if got := classifyRemote(model.Addr{IP: ip, Port: 443}); got != tc.want {
			t.Errorf("classifyRemote(%s) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

func TestSortAppConnections(t *testing.T) {
	rows := []model.Binding{
		testConnection(1, "127.0.0.1:5000", model.Established, 1, "node", "dev"),
		testConnection(2, "8.8.8.8:443", model.Established, 1, "node", "dev"),
		testConnection(3, "192.168.1.10:443", model.Established, 1, "node", "dev"),
	}
	sortAppConnections(rows)
	got := []remoteClass{
		classifyRemote(rows[0].Socket.Remote),
		classifyRemote(rows[1].Socket.Remote),
		classifyRemote(rows[2].Socket.Remote),
	}
	want := []remoteClass{remoteExternal, remoteLAN, remoteLoopback}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sorted[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestSortOutboundScopeFirst(t *testing.T) {
	rows := []model.Binding{
		testConnection(1, "127.0.0.1:5000", model.Established, 1, "Alpha", "dev"),
		testConnection(2, "8.8.8.8:443", model.Established, 1, "Beta", "dev"),
		testConnection(3, "192.168.1.10:443", model.Established, 1, "Alpha", "dev"),
	}
	sortOutboundConnections(rows)
	got := []remoteClass{
		classifyRemote(rows[0].Socket.Remote),
		classifyRemote(rows[1].Socket.Remote),
		classifyRemote(rows[2].Socket.Remote),
	}
	want := []remoteClass{remoteExternal, remoteLAN, remoteLoopback}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sorted[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestServiceName(t *testing.T) {
	cases := map[uint16]string{443: "https", 80: "http", 53: "domain", 4070: "spotify", 9999: ""}
	for port, want := range cases {
		if got := serviceName(port); got != want {
			t.Errorf("serviceName(%d) = %q, want %q", port, got, want)
		}
	}
}

func TestSummaryBuild(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	accepted := testConnection(8080, "54.1.1.1:443", model.Established, 1, "Spotify", "dev")
	a := testConnection(50000, "162.159.134.234:443", model.Established, 2, "Spotify", "dev")
	b := testConnection(50001, "162.159.134.234:443", model.Established, 3, "Discord", "dev")
	c := testConnection(50002, "8.8.8.8:53", model.Established, 4, "Firefox", "dev")
	lan := testConnection(50003, "192.168.1.10:443", model.Established, 4, "Firefox", "dev")
	loop := testConnection(50004, "127.0.0.1:9000", model.Established, 4, "Firefox", "dev")

	m := testModel(listener, accepted, a, b, c, lan, loop)
	m.buildSummary()

	if len(m.summaryRows) != 2 {
		t.Fatalf("summary rows = %d, want 2", len(m.summaryRows))
	}
	first := m.summaryRows[0]
	if first.Remote.String() != "162.159.134.234:443" || first.Service != "https" || first.Conns != 2 {
		t.Errorf("first summary = %+v", first)
	}
	if got := strings.Join(first.Apps, ", "); got != "Discord, Spotify" {
		t.Errorf("apps = %q, want Discord, Spotify", got)
	}
	second := m.summaryRows[1]
	if second.Remote.String() != "8.8.8.8:53" || second.Service != "domain" {
		t.Errorf("second summary = %+v", second)
	}
}

func TestSummaryView(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	accepted := testConnection(8080, "54.1.1.1:443", model.Established, 1, "Spotify", "dev")
	a := testConnection(50000, "162.159.134.234:443", model.Established, 2, "Spotify", "dev")

	m := testModel(listener, accepted, a)
	m.width = 100
	m.height = 24
	m.handleKey(key("E"))

	if !m.summary {
		t.Fatal("summary = false after E")
	}
	out := m.View().Content
	for _, want := range []string{"external endpoints", "REMOTE", "SERVICE", "https", "162.159.134.234:443"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary view missing %q:\n%s", want, out)
		}
	}
}

func TestSummaryDrillDown(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	a := testConnection(50000, "162.159.134.234:443", model.Established, 2, "Spotify", "dev")

	m := testModel(listener, a)
	m.width = 100
	m.height = 24
	m.handleKey(key("E"))
	m.handleKey(special(tea.KeyEnter))

	if m.summary {
		t.Fatal("summary = true after enter")
	}
	if !m.outboundOnly || m.filter != "162.159.134.234:443" {
		t.Fatalf("outboundOnly=%v filter=%q", m.outboundOnly, m.filter)
	}
	if len(m.activeRows()) != 1 {
		t.Fatalf("drill-down rows = %d, want 1", len(m.activeRows()))
	}
}

func TestSortConnectionsByApp(t *testing.T) {
	rows := []model.Binding{
		testConnection(1, "127.0.0.1:5000", model.Established, 1, "Zeta", "dev"),
		testConnection(2, "8.8.8.8:443", model.Established, 1, "Alpha", "dev"),
		testConnection(3, "127.0.0.1:6000", model.Established, 1, "Alpha", "dev"),
	}
	sortConnectionsByApp(rows)

	if got := firstProcessName(rows[0]); got != "Alpha" {
		t.Errorf("row0 app = %q, want Alpha", got)
	}
	if got := firstProcessName(rows[1]); got != "Alpha" {
		t.Errorf("row1 app = %q, want Alpha", got)
	}
	if got := classifyRemote(rows[0].Socket.Remote); got != remoteExternal {
		t.Errorf("Alpha external should sort before loopback, got %v", got)
	}
	if got := classifyRemote(rows[1].Socket.Remote); got != remoteLoopback {
		t.Errorf("row1 class = %v, want loopback", got)
	}
	if got := firstProcessName(rows[2]); got != "Zeta" {
		t.Errorf("row2 app = %q, want Zeta", got)
	}
}

func TestSummaryDrillBack(t *testing.T) {
	a := testConnection(50000, "162.159.134.234:443", model.Established, 2, "Discord", "dev")
	b := testConnection(50001, "35.186.224.24:443", model.Established, 3, "Spotify", "dev")

	m := testModel(a, b)
	m.width = 100
	m.height = 24
	m.handleKey(key("E"))
	m.handleKey(key("j"))
	want := m.selectedSummary().Remote.String()
	m.handleKey(special(tea.KeyEnter))

	if m.summaryBack == nil {
		t.Fatal("summaryBack = nil after drill-down")
	}
	if m.filter != want {
		t.Fatalf("drill-down filter = %q, want %q", m.filter, want)
	}

	m.handleKey(special(tea.KeyEscape))
	if !m.summary {
		t.Fatal("summary = false after esc")
	}
	if m.summaryBack != nil {
		t.Fatal("summaryBack not cleared after restore")
	}
	if got := m.selectedSummary(); got == nil || got.Remote.String() != want {
		t.Fatalf("restored selection = %+v, want %s", got, want)
	}

	m.handleKey(special(tea.KeyEnter))
	m.handleKey(key("E"))
	if !m.summary {
		t.Fatal("E did not return to summary")
	}
	if got := m.selectedSummary(); got == nil || got.Remote.String() != want {
		t.Fatalf("E-restored selection = %+v, want %s", got, want)
	}
}

func TestWrapLine(t *testing.T) {
	got := wrapLine("abcdefghij", 4)
	want := []string{"abcd", "efgh", "ij"}
	if len(got) != len(want) {
		t.Fatalf("wrapLine = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("wrapLine[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := wrapLine("abc", 10); len(got) != 1 || got[0] != "abc" {
		t.Errorf("short wrapLine = %#v", got)
	}
}

func TestChurnText(t *testing.T) {
	if got := churnText(0, 0); got != "" {
		t.Errorf("churnText(0,0) = %q, want empty", got)
	}
	if got := churnText(2, 1); got != "+2/-1" {
		t.Errorf("churnText(2,1) = %q, want +2/-1", got)
	}
}

func TestChurnTracking(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	a := testConnection(8080, "10.0.0.5:40000", model.Established, 1, "node", "dev")
	b := testConnection(8080, "10.0.0.5:40001", model.Established, 1, "node", "dev")

	m := testModel(listener, a)
	m.trackConnections()
	if m.churnNew != 0 || m.churnClosed != 0 {
		t.Fatalf("initial churn = +%d/-%d, want 0/0", m.churnNew, m.churnClosed)
	}

	m.bindings = []model.Binding{listener, a, b}
	m.rebuildBindings()
	m.trackConnections()
	if m.churnNew != 1 || m.churnClosed != 0 {
		t.Fatalf("added churn = +%d/-%d, want +1/0", m.churnNew, m.churnClosed)
	}
	if n, c := m.churnForListener(listener); n != 1 || c != 0 {
		t.Errorf("listener churn = +%d/-%d, want +1/0", n, c)
	}

	m.bindings = []model.Binding{listener, b}
	m.rebuildBindings()
	m.trackConnections()
	if m.churnNew != 0 || m.churnClosed != 1 {
		t.Fatalf("closed churn = +%d/-%d, want 0/1", m.churnNew, m.churnClosed)
	}
}

func TestPeerSummary(t *testing.T) {
	rows := []model.Binding{
		testConnection(8080, "10.0.0.5:40000", model.Established, 1, "node", "dev"),
		testConnection(8080, "10.0.0.5:40001", model.Established, 1, "node", "dev"),
		testConnection(8080, "10.0.0.6:40002", model.Established, 1, "node", "dev"),
		testConnection(8080, "10.0.0.7:40003", model.Established, 1, "node", "dev"),
	}
	got := peerSummary(rows, 2)
	want := "10.0.0.5 x2 · 10.0.0.6 x1 · +1 more"
	if got != want {
		t.Errorf("peerSummary = %q, want %q", got, want)
	}
}

func TestTwoPanePeers(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	conn := testConnection(8080, "10.0.0.5:40000", model.Established, 1, "node", "dev")

	m := testModel(listener, conn)
	m.width = 140
	m.height = 30
	m.showConns = true
	m.applyFilter()
	m.trackConnections()

	out := m.View().Content
	if !strings.Contains(out, "peers") || !strings.Contains(out, "10.0.0.5 x1") {
		t.Errorf("two-pane view missing peer summary:\n%s", out)
	}
}

func TestStatusLineLoadingOnlyInitial(t *testing.T) {
	m := New(Options{Title: "all ports"})
	m.loading = true
	if !strings.Contains(m.statusLine(80), "loading...") {
		t.Errorf("initial load status = %q, want loading", m.statusLine(80))
	}

	m.lastRefresh = time.Now()
	if got := m.statusLine(80); strings.Contains(got, "loading...") || strings.Contains(got, "refreshing") {
		t.Errorf("routine refresh status = %q, want no loading indicator", got)
	}
}

func TestChurnRenders(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node", "dev")
	conn := testConnection(8080, "10.0.0.5:40000", model.Established, 1, "node", "dev")
	m := testModel(listener, conn)
	m.width = 90
	m.showConns = true
	m.churnNew = 1
	m.churnClosed = 2
	m.applyFilter()
	out := m.View().Content
	if !strings.Contains(out, "+1/-2") {
		t.Errorf("connections header missing churn:\n%s", out)
	}
}

func TestTruncate(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"abc", 5, "abc"},
		{"abcdef", 5, "ab..."},
		{"abcdef", 0, ""},
	}
	for _, tc := range cases {
		if got := truncate(tc.in, tc.width); got != tc.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tc.in, tc.width, got, tc.want)
		}
	}

	wide := truncate("日本語", 5)
	if textWidth(wide) > 5 || !strings.HasSuffix(wide, "...") {
		t.Errorf("wide truncate = %q (width %d), want width <= 5 with tail", wide, textWidth(wide))
	}
}

func TestNoteText(t *testing.T) {
	b := model.Binding{Hint: "forwarded", DualStack: true, ReusePort: true, Shared: true, GroupSize: 2}
	got := noteText(b)
	for _, want := range []string{"forwarded", "dual-stack", "reuseport x2", "shared socket"} {
		if !strings.Contains(got, want) {
			t.Errorf("noteText = %q, missing %q", got, want)
		}
	}
}

func TestUDPToggleRefetches(t *testing.T) {
	var got []bool
	m := New(Options{
		Title: "all ports",
		Fetch: func(_ context.Context, udp bool) ([]model.Binding, error) {
			got = append(got, udp)
			return nil, nil
		},
	})
	m.width, m.height = 120, 30

	if m.udp {
		t.Fatal("udp = true by default")
	}
	cmd := m.handleKey(key("u"))
	if !m.udp {
		t.Fatal("udp = false after u")
	}
	if cmd == nil {
		t.Fatal("u did not trigger a refresh")
	}
	_, _ = m.Update(cmd())
	if len(got) != 1 || !got[0] {
		t.Fatalf("fetch udp flags = %v, want [true]", got)
	}

	cmd = m.handleKey(key("u"))
	if m.udp {
		t.Fatal("udp = true after second u")
	}
	_, _ = m.Update(cmd())
	if len(got) != 2 || got[1] {
		t.Fatalf("fetch udp flags = %v, want [true false]", got)
	}
}

func TestClientOnlyHint(t *testing.T) {
	sshd := testBinding(22, model.TCP, 100, "sshd", "root")
	proxy := testBinding(443, model.TCP, 200, "haproxy", "root")
	inbound := testConnection(22, "10.0.0.5:5555", model.Established, 101, "sshd-session", "root")
	proxyOut := testConnection(50000, "10.0.0.6:443", model.Established, 200, "haproxy", "root")
	clientA := testConnection(50001, "15.204.238.218:443", model.Established, 300, "vespid-shield", "root")
	clientB := testConnection(50002, "[2604:2dc0:101:200::950]:18443", model.Established, 301, "driftkeep", "root")

	m := testModel(sshd, proxy, inbound, proxyOut, clientA, clientB)
	if got := m.clientOnlyProcessCount(); got != 2 {
		t.Fatalf("client-only count = %d, want 2", got)
	}
	hint := m.connectionScopeHint()
	for _, want := range []string{"2 client-only processes", "O outbound", "C all"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint = %q, missing %q", hint, want)
		}
	}

	m.allConns = true
	if hint := m.connectionScopeHint(); hint != "" {
		t.Errorf("all-connections hint = %q, want empty", hint)
	}
}

func TestTopologyRender(t *testing.T) {
	listener := testBinding(443, model.TCP, 100, "haproxy", "root")
	a := testConnection(50001, "8.8.8.8:443", model.Established, 101, "Firefox", "dev")
	b := testConnection(50002, "8.8.8.8:443", model.Established, 101, "Firefox", "dev")
	c := testConnection(50003, "9.9.9.9:443", model.Established, 102, "Firefox", "dev")
	b.Geo = &model.Geo{Country: "US", Org: "Google LLC"}

	m := testModel(listener, a, b, c)
	m.width, m.height = 120, 30
	m.topology = true
	out := m.View().Content

	for _, want := range []string{
		"topology", "haproxy", "Firefox",
		":443", "→", "8.8.8.8:443", "×2", "US · Google LLC",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("topology missing %q:\n%s", want, out)
		}
	}
}

func TestTopologyToggle(t *testing.T) {
	m := testModel(testBinding(443, model.TCP, 100, "haproxy", "root"))
	m.width, m.height = 120, 30
	m.handleKey(key("T"))
	if !m.topology {
		t.Fatal("topology = false after T")
	}
	if !strings.Contains(m.View().Content, "topology") {
		t.Errorf("topology view missing heading:\n%s", m.View().Content)
	}
	m.handleKey(key("j"))
	if m.topoOff != 1 {
		t.Errorf("topoOff = %d after j, want 1", m.topoOff)
	}
	m.handleKey(special(tea.KeyEscape))
	if m.topology {
		t.Fatal("topology = true after esc")
	}
}

func TestTopologyOption(t *testing.T) {
	m := New(Options{Topology: true})
	if !m.topology {
		t.Fatal("Topology option did not start in topology")
	}
}

func TestOutboundOption(t *testing.T) {
	m := New(Options{Outbound: true})
	m.width, m.height = 140, 30
	if !m.outboundOnly || !m.allConns || !m.showConns {
		t.Fatalf("outbound=%v allConns=%v showConns=%v, want all true", m.outboundOnly, m.allConns, m.showConns)
	}
	if m.activePane() != paneConnections {
		t.Fatalf("active pane = %v, want connections", m.activePane())
	}
}

func TestInspectorShowsGeoColumn(t *testing.T) {
	listener := testBinding(7768, model.TCP, 1, "Spotify", "dev")
	conn := testConnection(53919, "34.158.255.62:4070", model.Established, 2, "Spotify", "dev")
	conn.Geo = &model.Geo{Country: "US", Org: "Google LLC"}

	m := New(Options{Title: "all", Connections: true, GeoIP: true})
	m.width, m.height = 200, 30
	m.bindings = []model.Binding{listener, conn}
	m.rebuildBindings()
	m.applyFilter()

	out := m.View().Content
	for _, want := range []string{"GEO", "US · Google LLC"} {
		if !strings.Contains(out, want) {
			t.Errorf("inspector missing %q:\n%s", want, out)
		}
	}
}

func TestInspectorHidesGeoColumnWithoutDatabases(t *testing.T) {
	listener := testBinding(7768, model.TCP, 1, "Spotify", "dev")
	conn := testConnection(53919, "34.158.255.62:4070", model.Established, 2, "Spotify", "dev")
	conn.Geo = &model.Geo{Country: "US", Org: "Google LLC"}

	m := New(Options{Title: "all", Connections: true})
	m.width, m.height = 200, 30
	m.bindings = []model.Binding{listener, conn}
	m.rebuildBindings()
	m.applyFilter()

	if strings.Contains(m.View().Content, "GEO") {
		t.Errorf("inspector showed GEO without GeoIP:\n%s", m.View().Content)
	}
}

func TestConnectionsOptionKeepsListenerFocus(t *testing.T) {
	m := New(Options{Connections: true})
	m.width, m.height = 140, 30
	if m.focus != paneListeners {
		t.Fatalf("focus = %v, want listeners", m.focus)
	}
	if m.activePane() != paneListeners {
		t.Fatalf("active pane = %v, want listeners", m.activePane())
	}
	if !m.showConns {
		t.Fatal("connections pane should still be visible")
	}
}

func TestRefreshPreservesConnectionSelection(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	a := testConnection(50000, "8.8.8.8:443", model.Established, 1, "node server.js", "dev")
	b := testConnection(50001, "9.9.9.9:443", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, a, b)
	m.width, m.height = 140, 30
	m.showConns = true
	m.appScope = true
	m.focus = paneConnections
	m.applyFilter()

	for i, row := range m.filteredConnections {
		if connectionKey(row) == connectionKey(b) {
			m.connSel = i
		}
	}
	m.clampActive()
	if got := m.selectedConnBinding(); got == nil || connectionKey(*got) != connectionKey(b) {
		t.Fatalf("setup selection = %v, want %s", got, connectionKey(b))
	}

	// c sorts before a and b, shifting b's visible index.
	c := testConnection(50002, "1.1.1.1:443", model.Established, 1, "node server.js", "dev")
	_, _ = m.Update(bindingsMsg{bindings: []model.Binding{listener, a, b, c}})

	got := m.selectedConnBinding()
	if got == nil || connectionKey(*got) != connectionKey(b) {
		t.Errorf("selection after refresh = %v, want %s", got, connectionKey(b))
	}
}

func TestRefreshKeepsSelectionAcrossStateChange(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	a := testConnection(50000, "8.8.8.8:443", model.Established, 1, "node server.js", "dev")
	b := testConnection(50001, "9.9.9.9:443", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, a, b)
	m.width, m.height = 140, 30
	m.showConns = true
	m.appScope = true
	m.focus = paneConnections
	m.applyFilter()

	for i, row := range m.filteredConnections {
		if connectionKey(row) == connectionKey(a) {
			m.connSel = i
		}
	}
	m.clampActive()

	// Changing state reorders the rows but is still the same connection.
	a.Socket.State = model.CloseWait
	_, _ = m.Update(bindingsMsg{bindings: []model.Binding{listener, a, b}})

	got := m.selectedConnBinding()
	if got == nil || connectionKey(*got) != connectionKey(a) {
		t.Errorf("selection after state change = %v, want %s", got, connectionKey(a))
	}
}

func TestRefreshPreservesListenerSelectionWithFilter(t *testing.T) {
	other := testBinding(1234, model.TCP, 9, "python worker", "dev")
	one := testBinding(8080, model.TCP, 1, "node one", "dev")
	two := testBinding(9090, model.TCP, 2, "node two", "dev")

	m := testModel(other, one, two)
	m.filter = "node"
	m.applyFilter()
	m.listenerSel = 0
	m.clampActive()
	if got := m.selectedListenerBinding(); got == nil || listenerKey(*got) != listenerKey(one) {
		t.Fatalf("setup selection = %v, want %s", got, listenerKey(one))
	}

	_, _ = m.Update(bindingsMsg{bindings: []model.Binding{other, one, two}})

	got := m.selectedListenerBinding()
	if got == nil || listenerKey(*got) != listenerKey(one) {
		t.Errorf("selection after refresh = %v, want %s", got, listenerKey(one))
	}
}

func TestConnectionsPaneScopeLabel(t *testing.T) {
	listener := testBinding(8080, model.TCP, 1, "node server.js", "dev")
	conn := testConnection(8080, "10.0.0.5:51234", model.Established, 1, "node server.js", "dev")

	m := testModel(listener, conn)
	m.width = 140
	m.height = 30
	m.handleKey(key("c"))

	out := m.View().Content
	for _, want := range []string{"CONNECTIONS", ":8080", "connections: selected app"} {
		if !strings.Contains(out, want) {
			t.Errorf("connections pane missing %q:\n%s", want, out)
		}
	}
}
