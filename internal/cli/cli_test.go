package cli

import (
	"testing"
	"time"
)

func TestParsePorts(t *testing.T) {
	tests := []struct {
		arg  string
		want []PortRange
	}{
		{"3000", []PortRange{{3000, 3000}}},
		{":3000", []PortRange{{3000, 3000}}},
		{"8080-8090", []PortRange{{8080, 8090}}},
		{"8090-8080", []PortRange{{8080, 8090}}},
		{"3000,8080,5432", []PortRange{{3000, 3000}, {8080, 8080}, {5432, 5432}}},
	}
	for _, tt := range tests {
		got, err := parsePorts(tt.arg)
		if err != nil {
			t.Fatalf("parsePorts(%q): %v", tt.arg, err)
		}
		if len(got) != len(tt.want) {
			t.Fatalf("parsePorts(%q) = %v, want %v", tt.arg, got, tt.want)
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("parsePorts(%q)[%d] = %v, want %v", tt.arg, i, got[i], tt.want[i])
			}
		}
	}
}

func TestParsePortsInvalid(t *testing.T) {
	for _, arg := range []string{"0", "abc", "70000", "-5", ""} {
		if _, err := parsePorts(arg); err == nil {
			t.Errorf("parsePorts(%q) succeeded, want error", arg)
		}
	}
}

func TestFlagsAfterPorts(t *testing.T) {
	opt, err := Parse([]string{"3000", "--long", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if len(opt.Ports) != 1 || opt.Ports[0] != (PortRange{3000, 3000}) {
		t.Errorf("ports = %v", opt.Ports)
	}
	if !opt.Long || !opt.JSON {
		t.Errorf("Long=%v JSON=%v, want both true", opt.Long, opt.JSON)
	}
}

func TestCombinedShortFlags(t *testing.T) {
	opt, err := Parse([]string{"-au", "3000"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.All || !opt.UDP {
		t.Errorf("All=%v UDP=%v, want both true", opt.All, opt.UDP)
	}
}

func TestFlagValues(t *testing.T) {
	opt, err := Parse([]string{"3000", "--signal=kill", "--timeout", "2s", "--backend", "proc"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Signal != "KILL" {
		t.Errorf("Signal = %q, want KILL", opt.Signal)
	}
	if opt.Timeout.String() != "2s" {
		t.Errorf("Timeout = %s, want 2s", opt.Timeout)
	}
	if opt.Backend != "proc" {
		t.Errorf("Backend = %q, want proc", opt.Backend)
	}
}

func TestUnknownFlag(t *testing.T) {
	if _, err := Parse([]string{"3000", "--nope"}); err == nil {
		t.Fatal("expected an error for an unknown flag")
	}
}

func TestRDNSFlag(t *testing.T) {
	opt, err := Parse([]string{"--all", "--connections", "--rdns"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.RDNS || !opt.Connections || !opt.All {
		t.Errorf("RDNS=%v Connections=%v All=%v, want all true", opt.RDNS, opt.Connections, opt.All)
	}
}

func TestBareNumberTimeout(t *testing.T) {
	opt, err := Parse([]string{"3000", "--timeout", "5"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Timeout != 5*time.Second {
		t.Errorf("Timeout = %s, want 5s", opt.Timeout)
	}
}

func TestNoPortImpliesAll(t *testing.T) {
	for _, args := range [][]string{nil, {"--connections"}, {"--json"}, {"--report"}} {
		opt, err := Parse(args)
		if err != nil {
			t.Fatalf("Parse(%v): %v", args, err)
		}
		if !opt.All {
			t.Errorf("Parse(%v).All = false, want all ports by default", args)
		}
	}
}

func TestActionFlagsRequireExplicitPort(t *testing.T) {
	for _, args := range [][]string{
		{"--kill"}, {"--dry-run"}, {"--wait-free"}, {"--wait-open"}, {"--check"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("Parse(%v) succeeded without a port", args)
		}
	}
}

func TestTUIImpliesAll(t *testing.T) {
	opt, err := Parse([]string{"--tui"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.TUI || !opt.All {
		t.Errorf("TUI=%v All=%v, want both true", opt.TUI, opt.All)
	}
}

func TestTUIConflicts(t *testing.T) {
	for _, args := range [][]string{
		{"--tui", "--json"},
		{"--tui", "--porcelain"},
		{"--tui", "--kill"},
		{"--tui", "--check"},
		{"--tui", "--wait-free"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("Parse(%v) succeeded, want error", args)
		}
	}
}

func TestRefreshFlag(t *testing.T) {
	opt, err := Parse([]string{"3000", "--refresh", "2"})
	if err != nil {
		t.Fatal(err)
	}
	if opt.Refresh != 2*time.Second {
		t.Errorf("Refresh = %s, want 2s", opt.Refresh)
	}
}

func TestWatchFlag(t *testing.T) {
	opt, err := Parse([]string{"--watch"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.Watch || !opt.Report || !opt.Connections || !opt.All {
		t.Errorf("Watch=%v Report=%v Connections=%v All=%v, want all true", opt.Watch, opt.Report, opt.Connections, opt.All)
	}
	if opt.Full {
		t.Error("Full = true by default")
	}
}

func TestWatchFullFlag(t *testing.T) {
	opt, err := Parse([]string{"--watch", "--full"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.Full {
		t.Error("Full = false after --full")
	}
}

func TestFullRequiresWatch(t *testing.T) {
	if _, err := Parse([]string{"--full"}); err == nil {
		t.Fatal("expected an error for --full without --watch")
	}
}

func TestTUIAndGraphFlags(t *testing.T) {
	opt, err := Parse([]string{"-t"})
	if err != nil || !opt.TUI {
		t.Fatalf("-t: opt=%+v err=%v", opt, err)
	}
	opt, err = Parse([]string{"-g"})
	if err != nil || !opt.Topology || !opt.TUI {
		t.Fatalf("-g: opt=%+v err=%v", opt, err)
	}
	opt, err = Parse([]string{"--graph"})
	if err != nil || !opt.Topology || !opt.TUI {
		t.Fatalf("--graph: opt=%+v err=%v", opt, err)
	}
	opt, err = Parse([]string{"-tc"})
	if err != nil || !opt.TUI || !opt.Connections {
		t.Fatalf("-tc: opt=%+v err=%v", opt, err)
	}
	opt, err = Parse([]string{"-to"})
	if err != nil || !opt.TUI || !opt.Outbound {
		t.Fatalf("-to: opt=%+v err=%v", opt, err)
	}
	opt, err = Parse([]string{"-o"})
	if err != nil || !opt.TUI || !opt.Outbound {
		t.Fatalf("-o: opt=%+v err=%v", opt, err)
	}
	if _, err := Parse([]string{"-g", "--json"}); err == nil {
		t.Fatal("-g with --json should conflict")
	}
}

func TestGeoFlags(t *testing.T) {
	opt, err := Parse([]string{"--geo"})
	if err != nil || !opt.Geo {
		t.Fatalf("--geo: opt=%+v err=%v", opt, err)
	}
	opt, err = Parse([]string{"--no-geo"})
	if err != nil || !opt.NoGeo {
		t.Fatalf("--no-geo: opt=%+v err=%v", opt, err)
	}
	if _, err := Parse([]string{"--geo", "--no-geo"}); err == nil {
		t.Fatal("--geo and --no-geo should conflict")
	}
	opt, err = Parse([]string{"--geoip-dir", "/tmp/geoip", "--config", "cfg.json"})
	if err != nil || opt.GeoIPDir != "/tmp/geoip" || opt.ConfigPath != "cfg.json" {
		t.Fatalf("geo paths: opt=%+v err=%v", opt, err)
	}
}

func TestWatchRequiresPositiveRefresh(t *testing.T) {
	if _, err := Parse([]string{"--watch", "--refresh", "0"}); err == nil {
		t.Fatal("expected an error for --watch with --refresh 0")
	}
}

func TestWatchConflicts(t *testing.T) {
	for _, args := range [][]string{
		{"--watch", "--json"},
		{"--watch", "--porcelain"},
		{"--watch", "--long"},
		{"--watch", "--tui"},
		{"--watch", "--kill"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("Parse(%v) succeeded, want conflict", args)
		}
	}
}

func TestReportFlag(t *testing.T) {
	opt, err := Parse([]string{"--all", "--report"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.Report {
		t.Error("Report = false")
	}
	if !opt.Connections {
		t.Error("Report did not imply connection data")
	}
}

func TestReportConflicts(t *testing.T) {
	for _, args := range [][]string{
		{"--all", "--report", "--json"},
		{"--all", "--report", "--porcelain"},
		{"--all", "--report", "--long"},
		{"--all", "--report", "--quiet"},
		{"--all", "--report", "--tui"},
		{"--all", "--report", "--kill"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("Parse(%v) succeeded, want conflict", args)
		}
	}
}

func TestColorFlags(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"3000", "--color=always"}, "always"},
		{[]string{"3000", "--color"}, "always"},
		{[]string{"3000", "--color=never"}, "never"},
		{[]string{"3000", "--no-color"}, "never"},
	} {
		opt, err := Parse(tt.args)
		if err != nil {
			t.Fatalf("Parse(%v): %v", tt.args, err)
		}
		if opt.ColorMode != tt.want {
			t.Errorf("Parse(%v).ColorMode = %q, want %q", tt.args, opt.ColorMode, tt.want)
		}
	}
	if _, err := Parse([]string{"3000", "--color=sometimes"}); err == nil {
		t.Fatal("expected an error for invalid --color")
	}
}

func TestNoColorFlag(t *testing.T) {
	opt, err := Parse([]string{"3000", "--no-color"})
	if err != nil {
		t.Fatal(err)
	}
	if !opt.NoColor {
		t.Error("NoColor = false, want true")
	}
}
