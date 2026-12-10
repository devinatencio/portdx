package output

import (
	"bytes"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"portdx/internal/model"
)

var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(s string) string {
	return ansiPattern.ReplaceAllString(s, "")
}

func sampleBinding() model.Binding {
	return model.Binding{
		Socket: model.Socket{
			Proto:  model.TCP,
			Family: model.V6,
			Local:  model.Addr{IP: netip.MustParseAddr("::"), Port: 8080},
			State:  model.Listen,
		},
		Processes: []model.Process{{PID: 7, User: "dev", Cmd: "node server.js"}},
		ReusePort: true,
		DualStack: true,
		GroupSize: 3,
		Conns:     4,
		CloseWait: 1,
		TimeWait:  2,
	}
}

func connectionBinding() model.Binding {
	return model.Binding{
		Socket: model.Socket{
			Proto:  model.TCP,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("127.0.0.1"), Port: 8080},
			Remote: model.Addr{IP: netip.MustParseAddr("10.0.0.5"), Port: 51234},
			State:  model.Established,
		},
		Processes: []model.Process{{PID: 9, User: "dev", Cmd: "node"}},
	}
}

func hiddenBinding() model.Binding {
	return model.Binding{
		Socket: model.Socket{
			Proto:  model.TCP,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("0.0.0.0"), Port: 22},
			State:  model.Listen,
			UID:    0,
			UIDSet: true,
		},
		Hidden:       true,
		HiddenUser:   "root",
		HiddenDenied: true,
	}
}

func TestTableShowsHiddenOwner(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{hiddenBinding()}, Options{})
	out := buf.String()

	if !strings.Contains(out, "root") {
		t.Errorf("table missing socket owner:\n%s", out)
	}
	if !strings.Contains(out, "owner hidden (root); run as root") {
		t.Errorf("table missing hidden-owner note:\n%s", out)
	}
	found := false
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "0.0.0.0:22") {
			continue
		}
		found = true
		fields := strings.Fields(line)
		if len(fields) < 7 || fields[5] != "root" || fields[6] != "<hidden>" {
			t.Errorf("hidden row = %q, want USER root and PROCESS <hidden>", line)
		}
	}
	if !found {
		t.Errorf("table missing hidden listener:\n%s", out)
	}
}

func TestLongShowsHiddenOwner(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{hiddenBinding()}, Options{Long: true})
	out := buf.String()

	if !strings.Contains(out, "<hidden: root-owned socket>") {
		t.Errorf("long output missing hidden owner:\n%s", out)
	}
	if !strings.Contains(out, "run as root to resolve the PID") {
		t.Errorf("long output missing sudo hint:\n%s", out)
	}
}

func TestJSONIncludesHiddenOwner(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{hiddenBinding()}, Options{JSON: true})
	out := buf.String()

	for _, want := range []string{`"hidden": true`, `"hidden_user": "root"`, `"hidden_denied": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("JSON missing %s:\n%s", want, out)
		}
	}
}

func TestColorTableMatchesPlain(t *testing.T) {
	cases := []struct {
		name     string
		bindings []model.Binding
		opt      Options
	}{
		{"listener", []model.Binding{sampleBinding()}, Options{}},
		{"connection", []model.Binding{connectionBinding()}, Options{Connections: true}},
		{"hidden", []model.Binding{hiddenBinding()}, Options{}},
		{"rdns", func() []model.Binding {
			b := connectionBinding()
			b.RemoteHost = "peer.example"
			return []model.Binding{b}
		}(), Options{Connections: true, RDNS: true}},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var plain, colored bytes.Buffer
			Print(&plain, tt.bindings, tt.opt)
			tt.opt.Color = true
			Print(&colored, tt.bindings, tt.opt)
			if got, want := stripANSI(colored.String()), plain.String(); got != want {
				t.Errorf("colored table differs from plain\n-- got --\n%s\n-- want --\n%s", got, want)
			}
		})
	}
}

func TestColorTableHasSemanticColors(t *testing.T) {
	external := connectionBinding()
	external.Socket.Remote = model.Addr{IP: netip.MustParseAddr("8.8.8.8"), Port: 443}

	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding(), connectionBinding(), external}, Options{Connections: true, Color: true})
	out := buf.String()

	for _, want := range []string{
		"\x1b[1mPORT",            // header
		"\x1b[1;36m8080",         // port
		"\x1b[32mLISTEN",         // listening state
		"\x1b[33m10.0.0.5:51234", // LAN peer
		"\x1b[36m8.8.8.8:443",    // external peer
	} {
		if !strings.Contains(out, want) {
			t.Errorf("colored table missing %q:\n%q", want, out)
		}
	}
	if strings.Contains(out, "\x1b[36mESTABLISHED") {
		t.Errorf("ESTABLISHED should be neutral, not cyan:\n%q", out)
	}
}

func TestColorTableHonorsNoColor(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{Color: false})
	if strings.Contains(buf.String(), "\x1b[") {
		t.Errorf("plain table contains ANSI escapes:\n%q", buf.String())
	}
}

func TestRemoteColorRole(t *testing.T) {
	cases := []struct {
		addr string
		want colorRole
	}{
		{"8.8.8.8", roleExternal},
		{"192.168.1.10", roleWarning},
		{"10.0.0.5", roleWarning},
		{"127.0.0.1", roleLoopback},
		{"::1", roleLoopback},
	}
	for _, tt := range cases {
		addr := model.Addr{IP: netip.MustParseAddr(tt.addr), Port: 443}
		if got := remoteColorRole(addr); got != tt.want {
			t.Errorf("remoteColorRole(%s) = %v, want %v", tt.addr, got, tt.want)
		}
	}
}

func TestReportSections(t *testing.T) {
	external := connectionBinding()
	external.Socket.Remote = model.Addr{IP: netip.MustParseAddr("8.8.8.8"), Port: 443}
	external.Processes = []model.Process{{PID: 11, User: "dev", Cmd: "curl"}}
	external.RemoteHost = "dns.google"

	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding(), connectionBinding(), external}, Options{
		Report:      true,
		ReportTitle: "all ports",
	})
	out := buf.String()

	for _, want := range []string{
		"portdx  all ports  report",
		"1 listener · 2 connections · 1 external peer",
		"LISTENERS",
		"CONNECTIONS",
		"EXTERNAL PEERS",
		"external 1",
		"LAN 1",
		"10.0.0.5:51234",
		"8.8.8.8:443",
		"https",
		"curl",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q:\n%s", want, out)
		}
	}

	order := []string{"LISTENERS", "CONNECTIONS", "EXTERNAL PEERS"}
	last := -1
	for _, section := range order {
		i := strings.Index(out, section)
		if i < 0 {
			t.Fatalf("report missing section %q", section)
		}
		if i < last {
			t.Errorf("section %q appears out of order", section)
		}
		last = i
	}
}

func TestReportOmitsEmptySections(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{Report: true})
	out := buf.String()
	if !strings.Contains(out, "LISTENERS") {
		t.Errorf("report missing listeners section:\n%s", out)
	}
	if strings.Contains(out, "CONNECTIONS") || strings.Contains(out, "EXTERNAL PEERS") {
		t.Errorf("report should omit empty connection/peer sections:\n%s", out)
	}
}

func TestReportNoSockets(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, nil, Options{Report: true})
	if !strings.Contains(buf.String(), "no matching sockets") {
		t.Errorf("empty report missing placeholder:\n%s", buf.String())
	}
}

func TestReportWatchInterval(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{
		Report:        true,
		WatchInterval: time.Second,
	})
	if !strings.Contains(buf.String(), "watch 1s") {
		t.Errorf("report missing watch interval:\n%s", buf.String())
	}
}

func timeWaitBinding(localPort uint16, remote string) model.Binding {
	addr, err := netip.ParseAddrPort(remote)
	if err != nil {
		panic(err)
	}
	return model.Binding{
		Socket: model.Socket{
			Proto:  model.TCP,
			Family: model.V4,
			Local:  model.Addr{IP: netip.MustParseAddr("0.0.0.0"), Port: localPort},
			Remote: model.Addr{IP: addr.Addr(), Port: addr.Port()},
			State:  model.TimeWait,
		},
	}
}

func watchBindings() []model.Binding {
	bindings := []model.Binding{sampleBinding(), hiddenBinding()}
	for i := 0; i < 20; i++ {
		b := connectionBinding()
		b.Socket.Local.Port = uint16(40000 + i)
		b.Socket.Remote = model.Addr{IP: netip.MustParseAddr("8.8.8.8"), Port: uint16(1000 + i)}
		b.Processes = []model.Process{{PID: 100 + i, User: "dev", Cmd: "client"}}
		bindings = append(bindings, b)
	}
	bindings = append(bindings, timeWaitBinding(443, "9.9.9.9:9999"))
	return bindings
}

func TestCompactWatchFitsHeight(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, watchBindings(), Options{
		Report:        true,
		ReportTitle:   "all ports",
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    100,
		WatchHeight:   30,
	})
	out := buf.String()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) > 30 {
		t.Fatalf("compact watch rendered %d lines, want <= 30:\n%s", len(lines), out)
	}
	for _, want := range []string{
		"portdx  all ports  report",
		"watch 1s",
		"updated 0s",
		"ctrl-c stop",
		"TIME_WAIT",
		"…",
		"--full",
		"portdx --tui",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("compact watch missing %q:\n%s", want, out)
		}
	}

	order := []string{"LISTENERS", "EXTERNAL PEERS", "CONNECTIONS"}
	last := -1
	for _, section := range order {
		i := strings.Index(out, section)
		if i < 0 {
			t.Fatalf("compact watch missing section %q:\n%s", section, out)
		}
		if i < last {
			t.Errorf("section %q appears out of order:\n%s", section, out)
		}
		last = i
	}
}

func TestCompactWatchShowsEverythingWhenItFits(t *testing.T) {
	bindings := []model.Binding{
		sampleBinding(),
		connectionBinding(),
		timeWaitBinding(443, "9.9.9.9:9999"),
	}
	var buf bytes.Buffer
	Print(&buf, bindings, Options{
		Report:        true,
		ReportTitle:   "all ports",
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    100,
		WatchHeight:   30,
	})
	out := buf.String()

	for _, want := range []string{"9.9.9.9:9999", "TIME_WAIT  (1)"} {
		if !strings.Contains(out, want) {
			t.Errorf("compact watch missing %q when there was room:\n%s", want, out)
		}
	}
	if strings.Contains(out, "showing") {
		t.Errorf("compact watch truncated rows despite free space:\n%s", out)
	}
	if strings.Contains(out, "TIME_WAIT hidden") {
		t.Errorf("compact watch called TIME_WAIT hidden while showing its rows:\n%s", out)
	}
}

func TestCompactWatchShowsMoreThanOldCaps(t *testing.T) {
	bindings := make([]model.Binding, 0, 15)
	for i := 0; i < 15; i++ {
		b := sampleBinding()
		b.Socket.Local.Port = uint16(8000 + i)
		bindings = append(bindings, b)
	}
	var buf bytes.Buffer
	Print(&buf, bindings, Options{
		Report:        true,
		ReportTitle:   "all ports",
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    100,
		WatchHeight:   60,
	})
	out := buf.String()
	for _, want := range []string{"LISTENERS  (15)", ":8014"} {
		if !strings.Contains(out, want) {
			t.Errorf("compact watch missing %q on a tall terminal:\n%s", want, out)
		}
	}
	if strings.Contains(out, "LISTENERS  (15, showing") {
		t.Errorf("compact watch capped listeners despite free space:\n%s", out)
	}
}

func TestCompactWatchTinyHeight(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, watchBindings(), Options{
		Report:        true,
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    100,
		WatchHeight:   14,
	})
	out := buf.String()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) > 14 {
		t.Fatalf("compact watch rendered %d lines, want <= 14:\n%s", len(lines), out)
	}
	if !strings.Contains(out, "portdx") {
		t.Errorf("compact watch dropped the header:\n%s", out)
	}
}

func TestCompactWatchTwoColumn(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, watchBindings(), Options{
		Report:        true,
		ReportTitle:   "all ports",
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    200,
		WatchHeight:   45,
	})
	out := buf.String()

	found := false
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "CONNECTIONS") && strings.Contains(line, "EXTERNAL PEERS") && strings.Contains(line, "│") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("wide watch did not put connections and peers side by side:\n%s", out)
	}
	if !strings.Contains(out, "LISTENERS") {
		t.Errorf("wide watch missing listeners:\n%s", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) > 45 {
		t.Errorf("wide watch rendered %d lines, want <= 45", len(lines))
	}
}

func TestCompactWatchTwoColumnTinyHeight(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, watchBindings(), Options{
		Report:        true,
		ReportTitle:   "all ports",
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    200,
		WatchHeight:   16,
	})
	out := buf.String()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) > 16 {
		t.Fatalf("two-column watch rendered %d lines, want <= 16:\n%s", len(lines), out)
	}
	if !strings.Contains(out, "portdx") {
		t.Errorf("two-column watch dropped the header:\n%s", out)
	}
}

func TestCompactWatchNarrowStaysSingleColumn(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, watchBindings(), Options{
		Report:        true,
		ReportTitle:   "all ports",
		WatchInterval: time.Second,
		WatchCompact:  true,
		WatchWidth:    140,
		WatchHeight:   45,
	})
	out := buf.String()
	if strings.Contains(out, "│") {
		t.Errorf("narrow watch should not use two columns:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "CONNECTIONS") && strings.Contains(line, "EXTERNAL PEERS") {
			t.Errorf("narrow watch put sections on the same line: %q", line)
		}
	}
}

func TestCompactWatchFitsWidth(t *testing.T) {
	for _, width := range []int{80, 100, 160, 200} {
		var buf bytes.Buffer
		Print(&buf, watchBindings(), Options{
			Report:        true,
			ReportTitle:   "all ports",
			WatchInterval: time.Second,
			WatchCompact:  true,
			WatchWidth:    width,
			WatchHeight:   30,
		})
		for _, line := range strings.Split(buf.String(), "\n") {
			if got := utf8.RuneCountInString(stripANSI(line)); got > width {
				t.Errorf("width %d: line is %d runes: %q", width, got, line)
			}
		}
	}
}

func TestCompactWatchColorMatchesPlain(t *testing.T) {
	for _, width := range []int{100, 200} {
		var plain, colored bytes.Buffer
		opt := Options{
			Report:        true,
			ReportTitle:   "all ports",
			WatchInterval: time.Second,
			WatchCompact:  true,
			WatchWidth:    width,
			WatchHeight:   30,
		}
		Print(&plain, watchBindings(), opt)
		opt.Color = true
		Print(&colored, watchBindings(), opt)
		if got, want := stripANSI(colored.String()), plain.String(); got != want {
			t.Errorf("colored compact watch differs from plain at width %d\n-- got --\n%s\n-- want --\n%s", width, got, want)
		}
	}
}

func TestReportColorMatchesPlain(t *testing.T) {
	bindings := []model.Binding{sampleBinding(), connectionBinding()}
	var plain, colored bytes.Buffer
	Print(&plain, bindings, Options{Report: true, ReportTitle: "all ports"})
	Print(&colored, bindings, Options{Report: true, ReportTitle: "all ports", Color: true})
	if got, want := stripANSI(colored.String()), plain.String(); got != want {
		t.Errorf("colored report differs from plain\n-- got --\n%s\n-- want --\n%s", got, want)
	}
}

func TestGeoOutput(t *testing.T) {
	b := connectionBinding()
	b.Geo = &model.Geo{
		Country:     "US",
		CountryName: "United States",
		Region:      "CA",
		City:        "San Francisco",
		ASN:         15169,
		Org:         "Google LLC",
	}

	var long bytes.Buffer
	Print(&long, []model.Binding{b}, Options{Long: true})
	for _, want := range []string{
		"geo       US (United States) · CA · San Francisco",
		"asn       AS15169 Google LLC",
	} {
		if !strings.Contains(long.String(), want) {
			t.Errorf("long output missing %q:\n%s", want, long.String())
		}
	}

	var js bytes.Buffer
	Print(&js, []model.Binding{b}, Options{JSON: true})
	for _, want := range []string{`"geo"`, `"country": "US"`, `"asn": 15169`, `"org": "Google LLC"`} {
		if !strings.Contains(js.String(), want) {
			t.Errorf("JSON output missing %q:\n%s", want, js.String())
		}
	}

	if notes := strings.Join(notesFor(b), " · "); !strings.Contains(notes, "US · Google LLC") {
		t.Errorf("notes = %q, want geo note", notes)
	}
}

func TestNotesFor(t *testing.T) {
	b := model.Binding{DualStack: true, ReusePort: true, Shared: true, GroupSize: 4}
	got := strings.Join(notesFor(b), ", ")
	want := "dual-stack, reuseport x4, shared socket (fork)"
	if got != want {
		t.Errorf("notes = %q, want %q", got, want)
	}
}

func TestTableIncludesNotes(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{})
	out := buf.String()

	if !strings.Contains(out, "NOTES") {
		t.Errorf("table missing NOTES header:\n%s", out)
	}
	if !strings.Contains(out, "reuseport x3") {
		t.Errorf("table missing reuseport note:\n%s", out)
	}
	if !strings.Contains(out, "dual-stack") {
		t.Errorf("table missing dual-stack note:\n%s", out)
	}
}

func TestJSONIncludesGrouping(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{JSON: true})
	out := buf.String()

	for _, want := range []string{`"reuse_port": true`, `"dual_stack": true`, `"group_size": 3`, `"name": "node"`, `"active_connections": 4`, `"close_wait": 1`, `"time_wait": 2`, `"notes"`} {
		if !strings.Contains(out, want) {
			t.Errorf("JSON missing %s:\n%s", want, out)
		}
	}
}

func TestListenerTableShowsConns(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{})
	out := buf.String()
	if !strings.Contains(out, "CONNS") {
		t.Errorf("listener table missing CONNS header:\n%s", out)
	}
	if !strings.Contains(out, "close_wait 1") || !strings.Contains(out, "time_wait 2") {
		t.Errorf("listener table missing connection notes:\n%s", out)
	}
}

func TestListenerTableRightAlignsConns(t *testing.T) {
	short := sampleBinding()
	short.Socket.Local.Port = 8080
	short.Processes[0].Cmd = "short"
	short.Conns = 12

	long := sampleBinding()
	long.Socket.Local.Port = 8081
	long.Processes[0].Cmd = "long"
	long.Conns = 345

	var buf bytes.Buffer
	Print(&buf, []model.Binding{short, long}, Options{})

	shortEnd, longEnd := -1, -1
	for _, line := range strings.Split(buf.String(), "\n") {
		switch {
		case strings.HasPrefix(line, "8080"):
			if i := strings.Index(line, "12"); i >= 0 {
				shortEnd = i + len("12")
			}
		case strings.HasPrefix(line, "8081"):
			if i := strings.Index(line, "345"); i >= 0 {
				longEnd = i + len("345")
			}
		}
	}
	if shortEnd < 0 || longEnd < 0 {
		t.Fatalf("CONNS values missing:\n%s", buf.String())
	}
	if shortEnd != longEnd {
		t.Errorf("CONNS values not right-aligned: 12 ends at %d, 345 ends at %d\n%s", shortEnd, longEnd, buf.String())
	}
}

func TestListenerAgeUsesDefaultColor(t *testing.T) {
	header, rows := buildTable([]model.Binding{sampleBinding()}, Options{})
	col := -1
	for i, cell := range header {
		if cell.text == "AGE" {
			col = i
			break
		}
	}
	if col < 0 {
		t.Fatal("AGE column missing")
	}
	if got := rows[0][col].role; got != roleDefault {
		t.Errorf("AGE role = %v, want roleDefault", got)
	}
}

func TestListenerTableRightAlignsAge(t *testing.T) {
	short := sampleBinding()
	short.Socket.Local.Port = 8080
	short.Processes[0].Cmd = "short"
	short.Processes[0].Start = time.Now().Add(-3 * time.Minute)

	long := sampleBinding()
	long.Socket.Local.Port = 8081
	long.Processes[0].Cmd = "long"
	long.Processes[0].Start = time.Now().Add(-(18*24 + 16) * time.Hour)

	var buf bytes.Buffer
	Print(&buf, []model.Binding{short, long}, Options{})

	shortEnd, longEnd := -1, -1
	for _, line := range strings.Split(buf.String(), "\n") {
		switch {
		case strings.HasPrefix(line, "8080"):
			if i := strings.Index(line, "3m"); i >= 0 {
				shortEnd = i + len("3m")
			}
		case strings.HasPrefix(line, "8081"):
			if i := strings.Index(line, "18d16h"); i >= 0 {
				longEnd = i + len("18d16h")
			}
		}
	}
	if shortEnd < 0 || longEnd < 0 {
		t.Fatalf("AGE values missing:\n%s", buf.String())
	}
	if shortEnd != longEnd {
		t.Errorf("AGE values not right-aligned: 3m ends at %d, 18d16h ends at %d\n%s", shortEnd, longEnd, buf.String())
	}
}

func TestConnectionTableShowsRemote(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{connectionBinding()}, Options{Connections: true})
	out := buf.String()
	if !strings.Contains(out, "REMOTE") {
		t.Errorf("connection table missing REMOTE header:\n%s", out)
	}
	if !strings.Contains(out, "10.0.0.5:51234") {
		t.Errorf("connection table missing remote peer:\n%s", out)
	}
	if strings.Contains(out, "CONNS") {
		t.Errorf("connection table should not show CONNS:\n%s", out)
	}
}

func TestConnectionTableOmitsProcessAge(t *testing.T) {
	b := connectionBinding()
	b.Processes[0].Start = time.Now().Add(-72 * time.Hour)
	var buf bytes.Buffer
	Print(&buf, []model.Binding{b}, Options{Connections: true})
	out := buf.String()
	if strings.Contains(out, "AGE") {
		t.Errorf("connection table should not show AGE:\n%s", out)
	}
	if strings.Contains(out, "3d") || strings.Contains(out, "72h") {
		t.Errorf("connection table rendered process age:\n%s", out)
	}
}

func TestListenerTableShowsAge(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{sampleBinding()}, Options{})
	if !strings.Contains(buf.String(), "AGE") {
		t.Errorf("listener table missing AGE header:\n%s", buf.String())
	}
}

func TestConnectionTableShowsRemoteHost(t *testing.T) {
	b := connectionBinding()
	b.RemoteHost = "peer.example"
	var buf bytes.Buffer
	Print(&buf, []model.Binding{b}, Options{Connections: true})
	out := buf.String()
	if !strings.Contains(out, "HOST") || !strings.Contains(out, "peer.example") {
		t.Errorf("connection table missing remote host:\n%s", out)
	}
}

func TestConnectionTableShowsHostColumnWhenRDNSEnabled(t *testing.T) {
	var buf bytes.Buffer
	Print(&buf, []model.Binding{connectionBinding()}, Options{Connections: true, RDNS: true})
	if !strings.Contains(buf.String(), "HOST") {
		t.Errorf("connection table missing HOST column with --rdns:\n%s", buf.String())
	}
}

func TestJSONIncludesRemoteHost(t *testing.T) {
	b := connectionBinding()
	b.RemoteHost = "peer.example"
	var buf bytes.Buffer
	Print(&buf, []model.Binding{b}, Options{JSON: true})
	if !strings.Contains(buf.String(), `"remote_host": "peer.example"`) {
		t.Errorf("JSON missing remote_host:\n%s", buf.String())
	}
}

func TestLongIncludesRemoteHost(t *testing.T) {
	b := connectionBinding()
	b.RemoteHost = "peer.example"
	var buf bytes.Buffer
	Print(&buf, []model.Binding{b}, Options{Long: true})
	if !strings.Contains(buf.String(), "host      peer.example") {
		t.Errorf("long output missing remote host:\n%s", buf.String())
	}
}
