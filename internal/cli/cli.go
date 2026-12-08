// Package cli parses portdx's command line.
package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PortRange is an inclusive port range.
type PortRange struct {
	Lo, Hi uint16
}

func (r PortRange) Contains(port uint16) bool {
	return port >= r.Lo && port <= r.Hi
}

func (r PortRange) String() string {
	if r.Lo == r.Hi {
		return strconv.Itoa(int(r.Lo))
	}
	return fmt.Sprintf("%d-%d", r.Lo, r.Hi)
}

// Options is the parsed command line.
type Options struct {
	Ports       []PortRange
	All         bool
	UDP         bool
	Long        bool
	Connections bool
	Report      bool
	Watch       bool
	Full        bool
	RDNS        bool
	JSON        bool
	Porcelain   bool
	Quiet       bool
	Debug       bool
	Help        bool
	Version     bool
	Kill        bool
	Force       bool
	DryRun      bool
	Tree        bool
	WaitFree    bool
	WaitOpen    bool
	Check       bool
	TUI         bool
	Topology    bool
	Outbound    bool
	NoColor     bool
	ColorMode   string
	Signal      string
	Timeout     time.Duration
	Refresh     time.Duration
	Backend     string
	ConfigPath  string
	Geo         bool
	NoGeo       bool
	GeoIPDir    string
}

// Parse parses args. Flags may appear before or after positional ports.
func Parse(args []string) (Options, error) {
	opt := Options{
		Signal:    "TERM",
		Timeout:   5 * time.Second,
		Refresh:   time.Second,
		Backend:   "auto",
		ColorMode: "auto",
	}

	var ports []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			ports = append(ports, args[i+1:]...)
			i = len(args)

		case strings.HasPrefix(arg, "--"):
			name, value := arg[2:], ""
			if idx := strings.IndexByte(name, '='); idx >= 0 {
				name, value = name[:idx], name[idx+1:]
			}
			switch name {
			case "all":
				opt.All = true
			case "udp":
				opt.UDP = true
			case "long":
				opt.Long = true
			case "connections":
				opt.Connections = true
			case "report":
				opt.Report = true
			case "watch":
				opt.Watch = true
			case "full":
				opt.Full = true
			case "rdns", "reverse-dns":
				opt.RDNS = true
			case "json":
				opt.JSON = true
			case "porcelain":
				opt.Porcelain = true
			case "quiet":
				opt.Quiet = true
			case "debug":
				opt.Debug = true
			case "help":
				opt.Help = true
			case "version":
				opt.Version = true
			case "kill":
				opt.Kill = true
			case "force":
				opt.Force = true
			case "dry-run":
				opt.DryRun = true
			case "tree":
				opt.Tree = true
			case "wait-free":
				opt.WaitFree = true
			case "wait-open":
				opt.WaitOpen = true
			case "check":
				opt.Check = true
			case "tui":
				opt.TUI = true
			case "graph", "topology":
				opt.Topology = true
			case "outbound", "outbound-only":
				opt.Outbound = true
			case "no-color":
				opt.NoColor = true
				opt.ColorMode = "never"
			case "color":
				if value == "" {
					value = "always"
				}
				switch value {
				case "auto", "always", "never":
				default:
					return opt, fmt.Errorf("invalid --color %q (use auto, always, or never)", value)
				}
				opt.ColorMode = value
				if value == "never" {
					opt.NoColor = true
				}
			case "signal":
				if value == "" {
					if i+1 >= len(args) {
						return opt, fmt.Errorf("--signal needs a value")
					}
					i++
					value = args[i]
				}
				opt.Signal = strings.ToUpper(value)
			case "timeout":
				if value == "" {
					if i+1 >= len(args) {
						return opt, fmt.Errorf("--timeout needs a value")
					}
					i++
					value = args[i]
				}
				d, err := parseDurationFlag("timeout", value)
				if err != nil {
					return opt, err
				}
				opt.Timeout = d
			case "refresh":
				if value == "" {
					if i+1 >= len(args) {
						return opt, fmt.Errorf("--refresh needs a value")
					}
					i++
					value = args[i]
				}
				d, err := parseDurationFlag("refresh", value)
				if err != nil {
					return opt, err
				}
				opt.Refresh = d
			case "backend":
				if value == "" {
					if i+1 >= len(args) {
						return opt, fmt.Errorf("--backend needs a value")
					}
					i++
					value = args[i]
				}
				opt.Backend = strings.ToLower(value)
			case "config":
				if value == "" {
					if i+1 >= len(args) {
						return opt, fmt.Errorf("--config needs a path")
					}
					i++
					value = args[i]
				}
				opt.ConfigPath = value
			case "geo", "geoip":
				opt.Geo = true
			case "no-geo", "no-geoip":
				opt.NoGeo = true
			case "geoip-dir":
				if value == "" {
					if i+1 >= len(args) {
						return opt, fmt.Errorf("--geoip-dir needs a path")
					}
					i++
					value = args[i]
				}
				opt.GeoIPDir = value
			default:
				return opt, fmt.Errorf("unknown flag --%s", name)
			}

		case strings.HasPrefix(arg, "-") && len(arg) > 1:
			for _, c := range arg[1:] {
				switch c {
				case 'a':
					opt.All = true
				case 'u':
					opt.UDP = true
				case 'l':
					opt.Long = true
				case 'c':
					opt.Connections = true
				case 'k':
					opt.Kill = true
				case 't':
					opt.TUI = true
				case 'g':
					opt.Topology = true
				case 'o':
					opt.Outbound = true
				case 'h':
					opt.Help = true
				case 'v':
					opt.Version = true
				default:
					return opt, fmt.Errorf("unknown flag -%c", c)
				}
			}

		default:
			ports = append(ports, arg)
		}
	}

	for _, p := range ports {
		ranges, err := parsePorts(p)
		if err != nil {
			return opt, err
		}
		opt.Ports = append(opt.Ports, ranges...)
	}

	if opt.Geo && opt.NoGeo {
		return opt, fmt.Errorf("--geo and --no-geo cannot be combined")
	}
	if opt.Topology || opt.Outbound {
		opt.TUI = true
	}
	if opt.Watch {
		opt.Report = true
	}
	if opt.Report {
		opt.Connections = true
	}
	if opt.Full && !opt.Watch {
		return opt, fmt.Errorf("--full requires --watch")
	}
	if opt.Watch && opt.Refresh <= 0 {
		return opt, fmt.Errorf("--watch requires a positive --refresh interval")
	}

	if len(opt.Ports) == 0 && !opt.All && !opt.Help && !opt.Version {
		// Read-only inspection with no port means "everything". Action flags
		// still require an explicit port so `portdx --kill` cannot accidentally
		// signal every listener on the machine.
		action := opt.Kill || opt.DryRun || opt.WaitFree || opt.WaitOpen || opt.Check
		if !action {
			opt.All = true
		}
	}
	if len(opt.Ports) == 0 && !opt.All && !opt.Help && !opt.Version {
		return opt, fmt.Errorf("an explicit port is required for --kill, --dry-run, --wait-*, or --check")
	}
	if (opt.JSON || opt.Porcelain) && opt.Kill {
		return opt, fmt.Errorf("--json/--porcelain cannot be combined with --kill")
	}
	if opt.WaitFree && len(opt.Ports) == 0 {
		return opt, fmt.Errorf("--wait-free requires an explicit port")
	}
	if opt.WaitOpen && len(opt.Ports) == 0 {
		return opt, fmt.Errorf("--wait-open requires an explicit port")
	}
	if opt.Check && len(opt.Ports) == 0 {
		return opt, fmt.Errorf("--check requires an explicit port")
	}
	if opt.Check && (opt.Kill || opt.WaitFree || opt.WaitOpen) {
		return opt, fmt.Errorf("--check cannot be combined with --kill/--wait-free/--wait-open")
	}
	if opt.TUI && (opt.JSON || opt.Porcelain || opt.Quiet || opt.Kill || opt.WaitFree || opt.WaitOpen || opt.Check || opt.DryRun) {
		return opt, fmt.Errorf("--tui cannot be combined with output/action flags")
	}
	if opt.Report && (opt.JSON || opt.Porcelain || opt.Long || opt.Quiet || opt.TUI ||
		opt.Kill || opt.DryRun || opt.WaitFree || opt.WaitOpen || opt.Check) {
		return opt, fmt.Errorf("--report/--watch cannot be combined with JSON, porcelain, long, quiet, TUI, or action flags")
	}
	return opt, nil
}

// parseDurationFlag accepts Go durations ("500ms", "2s") and bare seconds
// ("5" == "5s").
func parseDurationFlag(name, value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err == nil {
		return d, nil
	}
	if secs, nerr := strconv.Atoi(value); nerr == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, nil
	}
	return 0, fmt.Errorf("invalid --%s %q: %w", name, value, err)
}

func parsePorts(s string) ([]PortRange, error) {
	var out []PortRange
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		part = strings.TrimPrefix(part, ":")
		if part == "" {
			continue
		}

		loStr, hiStr := part, part
		if idx := strings.IndexByte(part, '-'); idx >= 0 {
			loStr, hiStr = part[:idx], part[idx+1:]
		}
		lo, err := parsePort(loStr)
		if err != nil {
			return nil, err
		}
		hi, err := parsePort(hiStr)
		if err != nil {
			return nil, err
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		out = append(out, PortRange{Lo: lo, Hi: hi})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("invalid port %q", s)
	}
	return out, nil
}

func parsePort(s string) (uint16, error) {
	s = strings.TrimSpace(s)
	v, err := strconv.ParseUint(s, 10, 16)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("invalid port %q", s)
	}
	return uint16(v), nil
}

// Usage is the help text.
const Usage = `portdx - find and free TCP/UDP ports

Usage:
  portdx [PORT...] [flags]
  portdx                 all listening sockets
  portdx --all [flags]

Ports:
  3000            one port
  :3000           same, lsof-style
  8080-8090       a range
  3000,8080,5432  several

Flags:
  -a, --all           all listening sockets (default with no ports)
  -u, --udp           include UDP (TCP is the default)
  -l, --long          detailed output
  -c, --connections   include established connections
      --report        grouped report: listeners, connections, peers
      --watch         refresh the report continuously (implies --report)
      --full          with --watch, print the full report (no compact view)
      --refresh=1s    TUI/watch refresh interval (0 disables TUI)
      --rdns          reverse-DNS lookup for remote peers
      --json          machine-readable output (schema version 1)
      --porcelain     print owner PIDs only, one per line
      --quiet         no output; exit code only
  -k, --kill          terminate the listener(s)
      --force         skip confirmation and system-process refusal
      --dry-run       show what would be killed, send nothing
      --tree          signal the whole process group
      --signal=NAME   first signal (default TERM)
      --timeout=5s    grace period before SIGKILL, or wait timeout
      --wait-free     block until the port has no listener
      --wait-open     block until a listener appears
      --check         attempt to bind the port
  -t, --tui           interactive full-screen view (Linux/macOS)
  -g, --graph         start the TUI in topology view (implies --tui)
  -o, --outbound      start the TUI in outbound-only view (implies --tui)
      --color=WHEN    color: auto, always, never (default auto)
      --no-color      disable color (CLI and TUI)
      --backend=NAME  netlink or proc (Linux), lsof (macOS)
      --geo           enable GeoIP when databases are found (default: auto)
      --no-geo        disable GeoIP
      --geoip-dir=DIR GeoIP MMDB directory (or PORTDX_GEOIP_DIR)
      --config=PATH   JSON configuration file
      --debug         print backend diagnostics
  -h, --help          show this help
  -v, --version       show version

Exit codes:
  0 found / success    1 not found or still busy    2 usage error
  3 permission denied  4 refused to kill
`
