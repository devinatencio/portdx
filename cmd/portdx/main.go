package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"portdx/internal/cli"
	"portdx/internal/config"
	"portdx/internal/geoip"
	"portdx/internal/model"
	"portdx/internal/output"
	"portdx/internal/rdns"
	"portdx/internal/resolve"
	"portdx/internal/terminate"
	"portdx/internal/termsize"
	"portdx/internal/tui"
)

var version = "0.9.26"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	opt, err := cli.Parse(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}
	if opt.Help {
		fmt.Print(cli.Usage)
		return 0
	}
	if opt.Version {
		fmt.Printf("portdx %s\n", version)
		return 0
	}
	if err := validateBackend(opt.Backend); err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}

	ctx := context.Background()
	if opt.Debug {
		active := opt.Backend
		if active == "" || active == "auto" {
			active = resolve.Name()
		}
		fmt.Fprintf(os.Stderr, "portdx: backend=%s os=%s\n", active, runtime.GOOS)
	}

	var geo *geoip.Resolver
	if needsGeo(opt) {
		geo, err = openGeo(opt)
		if err != nil {
			fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
			return 2
		}
		if geo != nil {
			defer geo.Close()
		}
	}

	switch {
	case opt.TUI:
		return runTUI(ctx, opt, geo)
	case opt.Check:
		return check(ctx, opt)
	case opt.WaitFree:
		return waitFree(ctx, opt)
	case opt.WaitOpen:
		return waitOpen(ctx, opt)
	case opt.Kill:
		return kill(ctx, opt)
	case opt.Watch:
		return watchReport(ctx, opt, geo)
	default:
		return inspect(ctx, opt, geo)
	}
}

func needsGeo(opt cli.Options) bool {
	if opt.TUI || opt.Watch {
		return true
	}
	if opt.Kill || opt.DryRun || opt.WaitFree || opt.WaitOpen || opt.Check || opt.Quiet || opt.Porcelain {
		return false
	}
	return true
}

func openGeo(opt cli.Options) (*geoip.Resolver, error) {
	file, path, err := config.Load(opt.ConfigPath, opt.ConfigPath != "")
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}

	enabled := true
	if file.GeoIP.Enabled != nil {
		enabled = *file.GeoIP.Enabled
	}
	if opt.NoGeo {
		enabled = false
	}
	if opt.Geo {
		enabled = true
	}

	if opt.Debug {
		if path == "" {
			path = "(default)"
		}
		fmt.Fprintf(os.Stderr, "portdx: config=%s\n", path)
	}

	if !enabled {
		if opt.Debug {
			fmt.Fprintln(os.Stderr, "portdx: geoip=disabled")
		}
		return nil, nil
	}

	dir := opt.GeoIPDir
	if dir == "" {
		dir = file.GeoIP.Dir
	}
	geo, err := geoip.Open(geoip.Config{
		Dir:     dir,
		Country: file.GeoIP.Country,
		City:    file.GeoIP.City,
		ASN:     file.GeoIP.ASN,
	})
	if err != nil {
		return nil, err
	}
	if opt.Debug {
		if geo == nil {
			fmt.Fprintln(os.Stderr, "portdx: geoip=none")
		} else {
			fmt.Fprintf(os.Stderr, "portdx: geoip=%s\n", geo.Summary())
			for _, warning := range geo.Warnings {
				fmt.Fprintf(os.Stderr, "portdx: geoip: %s\n", warning)
			}
		}
	}
	return geo, nil
}

func enrichGeo(geo *geoip.Resolver, bindings []model.Binding) {
	if geo == nil {
		return
	}
	for i := range bindings {
		if bindings[i].Socket.Remote.Port == 0 {
			continue
		}
		if info, ok := geo.Lookup(bindings[i].Socket.Remote.IP); ok {
			bindings[i].Geo = &info
		}
	}
}

func runTUI(ctx context.Context, opt cli.Options, geo *geoip.Resolver) int {
	if !isTTY(os.Stdin) || !isTTY(os.Stdout) {
		fmt.Fprintln(os.Stderr, "portdx: --tui requires an interactive terminal")
		return 2
	}

	fetch := func(ctx context.Context, udp bool) ([]model.Binding, error) {
		backend := backendOptions(opt)
		backend.UDP = udp
		bindings, err := resolve.Bindings(ctx, backend)
		if err != nil {
			return nil, err
		}
		// Keep all sockets so app/outbound/all-connections views can classify
		// outbound traffic and see helpers. The TUI filters the displayed
		// listener rows with ListenerMatch.
		out := make([]model.Binding, 0, len(bindings))
		for _, b := range bindings {
			if !udp && b.Socket.Proto == model.UDP {
				continue
			}
			out = append(out, b)
		}
		enrichGeo(geo, out)
		return out, nil
	}

	err := tui.Run(ctx, tui.Options{
		Title:         describePorts(opt),
		Refresh:       opt.Refresh,
		Color:         colorEnabled(opt),
		KillTimeout:   opt.Timeout,
		Connections:   opt.Connections,
		Topology:      opt.Topology,
		Outbound:      opt.Outbound,
		GeoIP:         geo != nil,
		RDNS:          opt.RDNS,
		UDP:           opt.UDP,
		ListenerMatch: func(port uint16) bool { return matchPort(port, opt.Ports, opt.All) },
		Fetch:         fetch,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}
	return 0
}

func validateBackend(name string) error {
	if name == "" || name == "auto" {
		return nil
	}
	switch runtime.GOOS {
	case "linux":
		if name == "netlink" || name == "proc" {
			return nil
		}
		return fmt.Errorf("backend %q is not available on linux (use netlink or proc)", name)
	case "darwin":
		if name == "lsof" {
			return nil
		}
		return fmt.Errorf("backend %q is not available on darwin (use lsof)", name)
	default:
		return fmt.Errorf("unsupported operating system %q", runtime.GOOS)
	}
}

func backendOptions(opt cli.Options) model.Options {
	return model.Options{UDP: opt.UDP, Backend: opt.Backend}
}

func inspect(ctx context.Context, opt cli.Options, geo *geoip.Resolver) int {
	bindings, err := resolve.Bindings(ctx, backendOptions(opt))
	if err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}
	if opt.Debug {
		fmt.Fprintf(os.Stderr, "portdx: %d sockets enumerated\n", len(bindings))
	}

	shown, timeWait := selectBindings(bindings, opt)
	if opt.RDNS && opt.Connections && !opt.Quiet && !opt.Porcelain {
		enrichRemoteHosts(ctx, rdns.New(rdns.DefaultTimeout), shown)
	}
	enrichGeo(geo, shown)
	if opt.Quiet {
		if len(shown) == 0 {
			return 1
		}
		return 0
	}
	if len(shown) == 0 && !opt.Report {
		if opt.JSON {
			output.Print(os.Stdout, nil, output.Options{JSON: true})
			return 1
		}
		if opt.Porcelain {
			return 1
		}
		fmt.Printf("No listener on %s.\n", describePorts(opt))
		if timeWait > 0 {
			fmt.Printf("%d socket(s) in TIME_WAIT (draining).\n", timeWait)
			fmt.Println("This is why you can get EADDRINUSE even though nothing is listening.")
			fmt.Println("Wait for the timeout to expire, or set SO_REUSEADDR in the server.")
		}
		return 1
	}

	output.Print(os.Stdout, shown, inspectOutputOptions(opt))
	return 0
}

func inspectOutputOptions(opt cli.Options) output.Options {
	out := output.Options{
		Long:         opt.Long,
		JSON:         opt.JSON,
		Porcelain:    opt.Porcelain,
		Connections:  opt.Connections,
		Report:       opt.Report,
		ReportTitle:  describePorts(opt),
		WatchCompact: opt.Watch && !opt.Full,
		RDNS:         opt.RDNS,
		Color:        colorEnabled(opt),
	}
	if opt.Watch {
		out.WatchInterval = opt.Refresh
	}
	return out
}

func watchReport(ctx context.Context, opt cli.Options, geo *geoip.Resolver) int {
	if !isTTY(os.Stdout) {
		fmt.Fprintln(os.Stderr, "portdx: --watch requires an interactive terminal (use --report for one-shot output)")
		return 2
	}
	if opt.Refresh <= 0 {
		fmt.Fprintln(os.Stderr, "portdx: --watch requires a positive --refresh interval")
		return 2
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	resolver := rdns.New(rdns.DefaultTimeout)
	if opt.Full {
		fmt.Fprint(os.Stdout, "\x1b[?25l") // hide cursor; keep scrollback
		defer fmt.Fprint(os.Stdout, "\x1b[?25h")
	} else {
		fmt.Fprint(os.Stdout, "\x1b[?1049h\x1b[?25l") // alternate screen, hide cursor
		defer fmt.Fprint(os.Stdout, "\x1b[?25h\x1b[?1049l")
	}

	var last time.Time
	for {
		age := time.Duration(0)
		if !last.IsZero() {
			age = time.Since(last)
		}
		if err := watchRenderOnce(ctx, opt, resolver, geo, age); err != nil {
			fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
			return 2
		}
		last = time.Now()
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(opt.Refresh):
		}
	}
}

func watchRenderOnce(ctx context.Context, opt cli.Options, resolver *rdns.Resolver, geo *geoip.Resolver, age time.Duration) error {
	bindings, err := resolve.Bindings(ctx, backendOptions(opt))
	if err != nil {
		return err
	}
	shown, _ := selectBindings(bindings, opt)
	if opt.RDNS && opt.Connections {
		enrichRemoteHosts(ctx, resolver, shown)
	}
	enrichGeo(geo, shown)
	out := inspectOutputOptions(opt)
	out.WatchAge = age
	if out.WatchCompact {
		if width, height, ok := termsize.Size(os.Stdout); ok {
			out.WatchWidth = width
			out.WatchHeight = height
		} else {
			out.WatchCompact = false
		}
	}
	fmt.Fprint(os.Stdout, "\x1b[H\x1b[2J")
	output.Print(os.Stdout, shown, out)
	return nil
}

func enrichRemoteHosts(ctx context.Context, resolver *rdns.Resolver, bindings []model.Binding) {
	addrs := make([]netip.Addr, 0)
	seen := make(map[netip.Addr]bool)
	for _, b := range bindings {
		addr := b.Socket.Remote
		if addr.Port == 0 || !addr.IP.IsValid() || addr.IP.IsLoopback() {
			continue
		}
		if seen[addr.IP] {
			continue
		}
		seen[addr.IP] = true
		addrs = append(addrs, addr.IP)
	}
	if len(addrs) == 0 {
		return
	}

	hosts := resolver.LookupAll(ctx, addrs)
	for i := range bindings {
		addr := bindings[i].Socket.Remote
		if addr.Port == 0 || !addr.IP.IsValid() {
			continue
		}
		if host := hosts[addr.IP.String()]; host != "" {
			bindings[i].RemoteHost = host
		}
	}
}

func selectBindings(all []model.Binding, opt cli.Options) (shown []model.Binding, timeWait int) {
	for _, b := range all {
		if !opt.UDP && b.Socket.Proto == model.UDP {
			continue
		}
		if !matchPort(b.Socket.Local.Port, opt.Ports, opt.All) {
			continue
		}
		switch b.Socket.State {
		case model.TimeWait:
			if !opt.All {
				timeWait++
			}
			if opt.Connections {
				shown = append(shown, b)
			}
		case model.Listen:
			shown = append(shown, b)
		default:
			if opt.Connections {
				shown = append(shown, b)
			}
		}
	}
	if opt.Connections {
		sortDisplayBindings(shown)
	}
	return shown, timeWait
}

// sortDisplayBindings puts listeners at the top and connections below them.
// Connections are grouped by local service, then state and peer, so the CLI
// view reads like the TUI: what is listening first, what it is talking to
// second.
func sortDisplayBindings(bs []model.Binding) {
	sort.SliceStable(bs, func(i, j int) bool {
		a, b := bs[i], bs[j]
		aListen := a.Socket.State == model.Listen
		bListen := b.Socket.State == model.Listen
		if aListen != bListen {
			return aListen
		}
		if a.Socket.Local.Port != b.Socket.Local.Port {
			return a.Socket.Local.Port < b.Socket.Local.Port
		}
		if a.Socket.Proto != b.Socket.Proto {
			return a.Socket.Proto < b.Socket.Proto
		}
		if aListen {
			return a.Socket.Local.String() < b.Socket.Local.String()
		}
		ra, rb := connectionStateRank(a.Socket.State), connectionStateRank(b.Socket.State)
		if ra != rb {
			return ra < rb
		}
		if ar, br := a.Socket.Remote.String(), b.Socket.Remote.String(); ar != br {
			return ar < br
		}
		return a.Socket.Local.String() < b.Socket.Local.String()
	})
}

func connectionStateRank(state model.State) int {
	switch state {
	case model.Established:
		return 0
	case model.SynSent, model.SynRecv:
		return 1
	case model.CloseWait, model.LastAck, model.Closing:
		return 2
	case model.TimeWait:
		return 3
	case model.Close:
		return 4
	default:
		return 5
	}
}

func matchPort(port uint16, ranges []cli.PortRange, all bool) bool {
	if all {
		return true
	}
	for _, r := range ranges {
		if r.Contains(port) {
			return true
		}
	}
	return false
}

func describePorts(opt cli.Options) string {
	if opt.All {
		return "all ports"
	}
	parts := make([]string, 0, len(opt.Ports))
	for _, r := range opt.Ports {
		parts = append(parts, r.String())
	}
	if len(parts) == 1 {
		return ":" + parts[0]
	}
	return "ports " + strings.Join(parts, ",")
}

func check(ctx context.Context, opt cli.Options) int {
	if opt.JSON || opt.Porcelain {
		fmt.Fprintln(os.Stderr, "portdx: --check does not support --json/--porcelain")
		return 2
	}
	bindings, err := resolve.Bindings(ctx, backendOptions(opt))
	if err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}

	failed := false
	for _, r := range opt.Ports {
		for port := r.Lo; ; port++ {
			busy, owner := listenerOn(bindings, port, opt.UDP)
			switch {
			case busy:
				if !opt.Quiet {
					if owner != "" {
						fmt.Printf(":%d is NOT bindable (listener present: %s)\n", port, owner)
					} else {
						fmt.Printf(":%d is NOT bindable (listener present)\n", port)
					}
				}
				failed = true
			case canBind(port, opt.UDP):
				if !opt.Quiet {
					fmt.Printf(":%d is bindable\n", port)
				}
			default:
				// No visible listener, but the bind still failed: usually a
				// TIME_WAIT socket or a permission problem.
				if !opt.Quiet {
					fmt.Printf(":%d is NOT bindable (bind failed; the port may be in TIME_WAIT)\n", port)
				}
				failed = true
			}
			if port == r.Hi {
				break
			}
		}
	}
	if failed {
		return 1
	}
	return 0
}

func listenerOn(bindings []model.Binding, port uint16, udp bool) (bool, string) {
	for _, b := range bindings {
		if b.Socket.Local.Port != port {
			continue
		}
		if udp && b.Socket.Proto != model.UDP {
			continue
		}
		if !udp && b.Socket.Proto != model.TCP {
			continue
		}
		if b.Socket.State != model.Listen {
			continue
		}
		if len(b.Processes) > 0 {
			p := b.Processes[0]
			return true, fmt.Sprintf("PID %d %s", p.PID, shorten(p.Cmd, 40))
		}
		return true, ""
	}
	return false, ""
}

func shorten(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "..."
}

func canBind(port uint16, udp bool) bool {
	addr := ":" + strconv.Itoa(int(port))
	if udp {
		pc, err := net.ListenPacket("udp", addr)
		if err != nil {
			return false
		}
		pc.Close()
		return true
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

func waitFree(ctx context.Context, opt cli.Options) int {
	if !opt.Quiet {
		fmt.Printf("Waiting for %s to be free...\n", describePorts(opt))
	}
	deadline := time.Now().Add(opt.Timeout)
	for {
		if busy, err := portBusy(ctx, opt); err == nil && !busy {
			if !opt.Quiet {
				fmt.Println("Port is free.")
			}
			return 0
		}
		if time.Now().After(deadline) {
			if !opt.Quiet {
				fmt.Fprintln(os.Stderr, "Timed out waiting for the port to be free.")
			}
			return 1
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitOpen(ctx context.Context, opt cli.Options) int {
	if !opt.Quiet {
		fmt.Printf("Waiting for %s to open...\n", describePorts(opt))
	}
	deadline := time.Now().Add(opt.Timeout)
	for {
		if busy, err := portBusy(ctx, opt); err == nil && busy {
			if !opt.Quiet {
				fmt.Println("Port is open.")
			}
			return 0
		}
		if time.Now().After(deadline) {
			if !opt.Quiet {
				fmt.Fprintln(os.Stderr, "Timed out waiting for the port to open.")
			}
			return 1
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func portBusy(ctx context.Context, opt cli.Options) (bool, error) {
	bindings, err := resolve.Bindings(ctx, backendOptions(opt))
	if err != nil {
		return false, err
	}
	shown, _ := selectBindings(bindings, opt)
	for _, b := range shown {
		if b.Socket.State == model.Listen {
			return true, nil
		}
	}
	return false, nil
}

func kill(ctx context.Context, opt cli.Options) int {
	bindings, err := resolve.Bindings(ctx, backendOptions(opt))
	if err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}
	shown, _ := selectBindings(bindings, opt)

	var listeners []model.Binding
	for _, b := range shown {
		if b.Socket.State == model.Listen {
			listeners = append(listeners, b)
		}
	}
	if len(listeners) == 0 {
		if !opt.Quiet {
			fmt.Printf("No listener on %s.\n", describePorts(opt))
		}
		return 1
	}

	targets := terminate.Collect(listeners)
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "portdx: the listener owner is not visible (try sudo)")
		return 3
	}

	if err := terminate.Check(targets, opt.Force); err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 4
	}

	if !opt.Quiet {
		sockets := 0
		for _, b := range listeners {
			sockets += max(1, b.GroupSize)
		}
		fmt.Printf("Found %d listener(s) on %s (%d process(es))\n", sockets, describePorts(opt), len(targets))
		seenHint := make(map[string]bool)
		for _, t := range targets {
			if t.Hint != "" && !seenHint[t.Hint] {
				fmt.Printf("  note: %s\n", t.Hint)
				seenHint[t.Hint] = true
			}
		}
		for _, t := range targets {
			fmt.Printf("  PID %-6d %-8s %s\n", t.PID, t.User, t.Cmd)
		}
		if len(seenHint) > 0 {
			fmt.Fprintln(os.Stderr, "warning: killing a forwarder does not stop the workload inside the container/VM")
		}
	}

	if opt.DryRun {
		if !opt.Quiet {
			fmt.Println("Dry run: no signals sent.")
		}
		return 0
	}

	if !opt.Force && isTTY(os.Stdin) {
		fmt.Printf("Send SIG%s? [y/N] ", opt.Signal)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		line = strings.TrimSpace(strings.ToLower(line))
		if line != "y" && line != "yes" {
			fmt.Println("Aborted.")
			return 0
		}
	}

	sig, err := parseSignal(opt.Signal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}

	// Signal and wait for the grace period. Signal re-checks each PID's start
	// time first, so a recycled PID is never signaled.
	if err := terminate.Signal(ctx, targets, sig, opt.Timeout, opt.Tree); err != nil {
		fmt.Fprintf(os.Stderr, "portdx: %v\n", err)
		return 2
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if busy, err := portBusy(ctx, opt); err == nil && !busy {
			if !opt.Quiet {
				fmt.Println("Port released.")
			}
			return 0
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !opt.Quiet {
		fmt.Println("Signals sent, but a listener is still present.")
	}
	return 1
}

func parseSignal(s string) (syscall.Signal, error) {
	s = strings.TrimPrefix(strings.ToUpper(s), "SIG")
	switch s {
	case "TERM", "15":
		return syscall.SIGTERM, nil
	case "KILL", "9":
		return syscall.SIGKILL, nil
	case "INT", "2":
		return syscall.SIGINT, nil
	case "HUP", "1":
		return syscall.SIGHUP, nil
	case "QUIT", "3":
		return syscall.SIGQUIT, nil
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 64 {
		return syscall.Signal(n), nil
	}
	return 0, fmt.Errorf("unknown signal %q", s)
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func colorEnabled(opt cli.Options) bool {
	switch opt.ColorMode {
	case "always":
		return true
	case "never":
		return false
	}
	if opt.NoColor || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return isTTY(os.Stdout)
}
