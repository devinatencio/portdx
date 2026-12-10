// Package output renders bindings as a table, long detail, JSON, or PID list.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"portdx/internal/model"
)

// Options selects a renderer.
type Options struct {
	Long          bool
	JSON          bool
	Porcelain     bool
	Connections   bool          // render remote peers and use the connections table
	Report        bool          // grouped human report
	ReportTitle   string        // requested ports or "all ports" for the report header
	WatchInterval time.Duration // non-zero when rendering a watch loop
	WatchCompact  bool          // fit the watch report to WatchWidth/WatchHeight
	WatchWidth    int           // terminal width for the compact watch report
	WatchHeight   int           // terminal height for the compact watch report
	WatchAge      time.Duration // time since the previous watch render
	RDNS          bool          // show the HOST column even when no PTR was found
	Color         bool          // colorize the human-readable table
}

// Print renders bindings using the selected format.
func Print(w io.Writer, bindings []model.Binding, opt Options) {
	switch {
	case opt.JSON:
		writeJSON(w, bindings)
	case opt.Porcelain:
		writePorcelain(w, bindings)
	case opt.Report:
		if opt.WatchCompact {
			writeWatchReport(w, bindings, opt)
		} else {
			writeReport(w, bindings, opt)
		}
	case opt.Long:
		writeLong(w, bindings)
	default:
		writeTable(w, bindings, opt)
	}
}

type colorRole uint8

const (
	roleDefault colorRole = iota
	roleHeader
	rolePort
	roleDim
	roleListen
	roleEstablished
	roleWarning
	roleDanger
	roleExternal
	roleLoopback
)

type tableCell struct {
	text string
	role colorRole
}

func writeTable(w io.Writer, bindings []model.Binding, opt Options) {
	header, rows := buildTable(bindings, opt)
	rightAlignColumn(header, rows, "CONNS")
	rightAlignColumn(header, rows, "AGE")
	if opt.Color {
		writeColorTable(w, header, rows)
		return
	}
	writePlainTable(w, header, rows)
}

// rightAlignColumn left-pads a column so tabwriter and the color renderer both
// produce the same right-aligned output.
func rightAlignColumn(header []tableCell, rows [][]tableCell, name string) {
	col := -1
	for i := range header {
		if header[i].text == name {
			col = i
			break
		}
	}
	if col < 0 {
		return
	}

	width := utf8.RuneCountInString(header[col].text)
	for _, row := range rows {
		if col < len(row) {
			if n := utf8.RuneCountInString(row[col].text); n > width {
				width = n
			}
		}
	}

	pad := func(cell *tableCell) {
		if n := width - utf8.RuneCountInString(cell.text); n > 0 {
			cell.text = strings.Repeat(" ", n) + cell.text
		}
	}
	pad(&header[col])
	for _, row := range rows {
		if col < len(row) {
			pad(&row[col])
		}
	}
}

func buildTable(bindings []model.Binding, opt Options) ([]tableCell, [][]tableCell) {
	showHost := opt.Connections && (opt.RDNS || anyRemoteHost(bindings))
	header := make([]tableCell, 0, 11)
	if opt.Connections {
		for _, h := range []string{"PORT", "PROTO", "ADDRESS", "REMOTE"} {
			header = append(header, tableCell{h, roleHeader})
		}
		if showHost {
			header = append(header, tableCell{"HOST", roleHeader})
		}
		for _, h := range []string{"STATE", "PID", "USER", "PROCESS", "NOTES"} {
			header = append(header, tableCell{h, roleHeader})
		}
	} else {
		for _, h := range []string{"PORT", "PROTO", "ADDRESS", "STATE", "PID", "USER", "PROCESS", "CONNS", "AGE", "NOTES"} {
			header = append(header, tableCell{h, roleHeader})
		}
	}

	rows := make([][]tableCell, 0, len(bindings))
	for _, b := range bindings {
		pid, user, proc, age := "-", "-", "-", "-"
		switch {
		case len(b.Processes) > 0:
			p := b.Processes[0]
			pid = strconv.Itoa(p.PID)
			user = p.User
			proc = shortCmd(p.DisplayName(), 48)
			if !p.Start.IsZero() {
				age = humanDuration(time.Since(p.Start))
			}
			if len(b.Processes) > 1 {
				proc += fmt.Sprintf(" (+%d)", len(b.Processes)-1)
			}
		case b.Hidden:
			user = "?"
			proc = "<hidden>"
			if b.HiddenUser != "" {
				user = b.HiddenUser
			}
		}
		notes := strings.Join(notesFor(b), ", ")

		pidRole := roleDefault
		if pid == "-" {
			pidRole = roleDim
		}
		userRole := roleDefault
		if b.Hidden {
			userRole = roleWarning
		} else if user == "-" {
			userRole = roleDim
		}
		procRole := roleDefault
		if b.Hidden {
			procRole = roleDim
		}
		notesRole := notesColorRole(b)

		if opt.Connections {
			remote := "-"
			if b.Socket.Remote.Port != 0 {
				remote = b.Socket.Remote.String()
			}
			host := "-"
			if b.RemoteHost != "" {
				host = shortHost(b.RemoteHost, 48)
			}
			row := []tableCell{
				{strconv.Itoa(int(b.Socket.Local.Port)), rolePort},
				{b.Socket.Proto.String(), roleDim},
				{b.Socket.Local.String(), roleDim},
				{remote, remoteColorRole(b.Socket.Remote)},
			}
			if showHost {
				row = append(row, tableCell{host, roleDim})
			}
			row = append(row,
				tableCell{string(b.Socket.State), stateColorRole(b.Socket.State)},
				tableCell{pid, pidRole},
				tableCell{user, userRole},
				tableCell{proc, procRole},
				tableCell{notes, notesRole},
			)
			rows = append(rows, row)
			continue
		}

		conns := "-"
		if b.Socket.State == model.Listen {
			conns = strconv.Itoa(b.Conns)
		}
		rows = append(rows, []tableCell{
			{strconv.Itoa(int(b.Socket.Local.Port)), rolePort},
			{b.Socket.Proto.String(), roleDim},
			{b.Socket.Local.String(), roleDefault},
			{string(b.Socket.State), stateColorRole(b.Socket.State)},
			{pid, pidRole},
			{user, userRole},
			{proc, procRole},
			{conns, roleDefault},
			{age, roleDefault},
			{notes, notesRole},
		})
	}
	return header, rows
}

func writePlainTable(w io.Writer, header []tableCell, rows [][]tableCell) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	writePlainRow(tw, header)
	for _, row := range rows {
		writePlainRow(tw, row)
	}
	_ = tw.Flush()
}

func writePlainRow(w io.Writer, cells []tableCell) {
	for i, cell := range cells {
		if i > 0 {
			fmt.Fprint(w, "\t")
		}
		fmt.Fprint(w, cell.text)
	}
	fmt.Fprintln(w)
}

func writeColorTable(w io.Writer, header []tableCell, rows [][]tableCell) {
	widths := make([]int, len(header))
	measure := func(cells []tableCell) {
		for i, cell := range cells {
			if i >= len(widths) {
				continue
			}
			if n := utf8.RuneCountInString(cell.text); n > widths[i] {
				widths[i] = n
			}
		}
	}
	measure(header)
	for _, row := range rows {
		measure(row)
	}

	writeColorRow(w, header, widths)
	for _, row := range rows {
		writeColorRow(w, row, widths)
	}
}

func writeColorRow(w io.Writer, cells []tableCell, widths []int) {
	for i, cell := range cells {
		text := cell.text
		if i < len(cells)-1 {
			if padding := widths[i] - utf8.RuneCountInString(text); padding > 0 {
				text += strings.Repeat(" ", padding)
			}
			text += "  "
		}
		fmt.Fprint(w, paint(cell.role, text))
	}
	fmt.Fprintln(w)
}

func style(enabled bool, role colorRole, text string) string {
	if !enabled {
		return text
	}
	return paint(role, text)
}

func paint(role colorRole, text string) string {
	if text == "" {
		return ""
	}
	code := ""
	switch role {
	case roleHeader:
		code = "1"
	case rolePort:
		code = "1;36"
	case roleDim, roleLoopback:
		code = "2"
	case roleListen:
		code = "32"
	case roleEstablished, roleExternal:
		code = "36"
	case roleWarning:
		code = "33"
	case roleDanger:
		code = "31"
	}
	if code == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func stateColorRole(state model.State) colorRole {
	switch state {
	case model.Listen:
		return roleListen
	case model.Established:
		return roleDefault
	case model.CloseWait, model.Closing, model.LastAck, model.SynSent, model.SynRecv:
		return roleWarning
	case model.TimeWait:
		return roleDim
	case model.Close:
		return roleDanger
	default:
		return roleDefault
	}
}

type remoteKind uint8

const (
	remoteUnknown remoteKind = iota
	remoteExternal
	remoteLAN
	remoteLoopback
)

func classifyRemote(addr model.Addr) remoteKind {
	ip := addr.IP.Unmap()
	switch {
	case addr.Port == 0 || !ip.IsValid() || ip.IsUnspecified():
		return remoteUnknown
	case ip.IsLoopback():
		return remoteLoopback
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return remoteLAN
	case ip.IsGlobalUnicast():
		return remoteExternal
	default:
		return remoteUnknown
	}
}

func remoteColorRole(addr model.Addr) colorRole {
	switch classifyRemote(addr) {
	case remoteLoopback:
		return roleLoopback
	case remoteLAN:
		return roleWarning
	case remoteExternal:
		return roleExternal
	default:
		return roleDefault
	}
}

func notesColorRole(b model.Binding) colorRole {
	if len(notesFor(b)) == 0 {
		return roleDefault
	}
	if b.Hidden || b.Hint != "" || b.Shared {
		return roleWarning
	}
	return roleDim
}

func writeLong(w io.Writer, bindings []model.Binding) {
	for i, b := range bindings {
		if i > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "* %s  %s  %s\n", b.Socket.Proto, b.Socket.Local, b.Socket.State)
		if b.Socket.State != model.Listen && b.Socket.Remote.Port != 0 {
			fmt.Fprintf(w, "  remote    %s\n", b.Socket.Remote)
		}
		if b.RemoteHost != "" {
			fmt.Fprintf(w, "  host      %s\n", b.RemoteHost)
		}
		if loc := b.Geo.Location(); loc != "" {
			fmt.Fprintf(w, "  geo       %s\n", loc)
		}
		if network := b.Geo.Network(); network != "" {
			fmt.Fprintf(w, "  asn       %s\n", network)
		}

		if len(b.Processes) == 0 {
			switch {
			case b.Hidden && b.HiddenUser != "":
				fmt.Fprintf(w, "  owner     <hidden: %s-owned socket>\n", b.HiddenUser)
			case b.Hidden:
				fmt.Fprintln(w, "  owner     <hidden>")
			default:
				fmt.Fprintln(w, "  owner     <none>")
			}
			if b.HiddenDenied {
				fmt.Fprintln(w, "  note      the process belongs to another user; run as root to resolve the PID")
			}
			if b.Hidden && b.Socket.UIDSet {
				fmt.Fprintf(w, "  socket    uid %d\n", b.Socket.UID)
			}
			continue
		}

		for j, p := range b.Processes {
			if j > 0 {
				fmt.Fprintln(w, "  ---")
			}
			fmt.Fprintf(w, "  pid       %d\n", p.PID)
			fmt.Fprintf(w, "  user      %s (%d)\n", p.User, p.UID)
			fmt.Fprintf(w, "  command   %s\n", p.Cmd)
			if p.Cwd != "" {
				fmt.Fprintf(w, "  cwd       %s\n", p.Cwd)
			}
			if !p.Start.IsZero() {
				fmt.Fprintf(w, "  started   %s (%s ago)\n",
					p.Start.Format("2006-01-02 15:04:05"),
					humanDuration(time.Since(p.Start)))
			}
			fmt.Fprintf(w, "  parent    %d\n", p.PPID)
		}
		label := "process"
		if len(b.Processes) > 1 {
			label = "processes"
		}
		if b.GroupSize > 1 {
			fmt.Fprintf(w, "  sockets   %d\n", b.GroupSize)
		}
		if b.Socket.Inode != 0 && b.GroupSize <= 1 {
			fmt.Fprintf(w, "  socket    inode %d (%d %s)\n", b.Socket.Inode, len(b.Processes), label)
		}
		if b.Hint != "" {
			fmt.Fprintf(w, "  note      %s\n", b.Hint)
		}
		if b.DualStack {
			fmt.Fprintln(w, "  note      dual-stack: IPv4 and IPv6 wildcard listeners collapsed")
		}
		if b.ReusePort {
			fmt.Fprintln(w, "  note      SO_REUSEPORT: multiple sockets share this endpoint")
		}
		if b.Shared {
			fmt.Fprintln(w, "  warning   shared socket (fork): killing one process may not free the port")
		}
		if b.Socket.State == model.Listen && (b.Conns+b.CloseWait+b.TimeWait) > 0 {
			fmt.Fprintf(w, "  conns     %d active, %d close_wait, %d time_wait\n", b.Conns, b.CloseWait, b.TimeWait)
		}
	}
}

func writePorcelain(w io.Writer, bindings []model.Binding) {
	seen := make(map[int]bool)
	var pids []int
	for _, b := range bindings {
		for _, p := range b.Processes {
			if !seen[p.PID] {
				seen[p.PID] = true
				pids = append(pids, p.PID)
			}
		}
	}
	sort.Ints(pids)
	for _, pid := range pids {
		fmt.Fprintln(w, pid)
	}
}

type jsonDoc struct {
	Version  string        `json:"version"`
	Bindings []jsonBinding `json:"bindings"`
}

type jsonBinding struct {
	Proto        string     `json:"proto"`
	Family       string     `json:"family"`
	Local        string     `json:"local"`
	Remote       string     `json:"remote,omitempty"`
	RemoteHost   string     `json:"remote_host,omitempty"`
	State        string     `json:"state"`
	Inode        uint64     `json:"inode,omitempty"`
	PID          int        `json:"pid,omitempty"`
	UID          uint32     `json:"uid,omitempty"`
	User         string     `json:"user,omitempty"`
	Name         string     `json:"name,omitempty"`
	Cmd          string     `json:"cmd,omitempty"`
	Cwd          string     `json:"cwd,omitempty"`
	Started      string     `json:"started_at,omitempty"`
	Age          int64      `json:"age_seconds,omitempty"`
	Hidden       bool       `json:"hidden,omitempty"`
	HiddenUser   string     `json:"hidden_user,omitempty"`
	HiddenDenied bool       `json:"hidden_denied,omitempty"`
	Shared       bool       `json:"shared,omitempty"`
	ReusePort    bool       `json:"reuse_port,omitempty"`
	DualStack    bool       `json:"dual_stack,omitempty"`
	GroupSize    int        `json:"group_size,omitempty"`
	PIDs         []int      `json:"pids,omitempty"`
	Notes        []string   `json:"notes,omitempty"`
	Hint         string     `json:"hint,omitempty"`
	Geo          *model.Geo `json:"geo,omitempty"`
	Active       int        `json:"active_connections,omitempty"`
	CloseWait    int        `json:"close_wait,omitempty"`
	TimeWait     int        `json:"time_wait,omitempty"`
}

func writeJSON(w io.Writer, bindings []model.Binding) {
	doc := jsonDoc{Version: "1", Bindings: make([]jsonBinding, 0, len(bindings))}
	now := time.Now()
	for _, b := range bindings {
		jb := jsonBinding{
			Proto:        b.Socket.Proto.String(),
			Family:       b.Socket.Family.String(),
			Local:        b.Socket.Local.String(),
			RemoteHost:   b.RemoteHost,
			State:        string(b.Socket.State),
			Hidden:       b.Hidden,
			HiddenUser:   b.HiddenUser,
			HiddenDenied: b.HiddenDenied,
			Shared:       b.Shared,
			ReusePort:    b.ReusePort,
			DualStack:    b.DualStack,
			GroupSize:    b.GroupSize,
			Notes:        notesFor(b),
			Hint:         b.Hint,
			Geo:          b.Geo,
			Active:       b.Conns,
			CloseWait:    b.CloseWait,
			TimeWait:     b.TimeWait,
		}
		if b.GroupSize <= 1 {
			jb.Inode = b.Socket.Inode
		}
		if b.Socket.Remote.Port != 0 {
			jb.Remote = b.Socket.Remote.String()
		}
		if len(b.Processes) > 0 {
			p := b.Processes[0]
			jb.PID = p.PID
			jb.UID = p.UID
			jb.User = p.User
			jb.Name = p.DisplayName()
			jb.Cmd = p.Cmd
			jb.Cwd = p.Cwd
			if !p.Start.IsZero() {
				jb.Started = p.Start.UTC().Format(time.RFC3339)
				jb.Age = int64(now.Sub(p.Start).Seconds())
			}
			for _, p := range b.Processes {
				jb.PIDs = append(jb.PIDs, p.PID)
			}
		}
		doc.Bindings = append(doc.Bindings, jb)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(doc)
}

func anyRemoteHost(bindings []model.Binding) bool {
	for _, b := range bindings {
		if b.RemoteHost != "" {
			return true
		}
	}
	return false
}

func shortHost(host string, max int) string {
	if max <= 0 || len(host) <= max {
		return host
	}
	if max <= 3 {
		return host[:max]
	}
	return host[:max-3] + "..."
}

func notesFor(b model.Binding) []string {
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
	return notes
}

func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		if m == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh%dm", h, m)
	default:
		days := int(d.Hours()) / 24
		h := int(d.Hours()) % 24
		return fmt.Sprintf("%dd%dh", days, h)
	}
}

func shortCmd(s string, n int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "..."
}
