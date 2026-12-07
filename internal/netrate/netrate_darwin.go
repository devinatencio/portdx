//go:build darwin

package netrate

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Read returns cumulative counters from `netstat -ibn`, excluding loopback.
func Read() (Counters, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "netstat", "-ibn").Output()
	if err != nil {
		return Counters{}, fmt.Errorf("netstat: %w", err)
	}
	return parseNetstat(string(out))
}

func parseNetstat(out string) (Counters, error) {
	var counters Counters
	seen := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[0] == "Name" {
			continue
		}
		name := strings.TrimSuffix(fields[0], "*")
		if name == "" || name == "lo0" || strings.HasPrefix(name, "lo") {
			continue
		}
		// netstat repeats interfaces for each address; use the first (link)
		// line so byte counters are not counted multiple times.
		if seen[name] {
			continue
		}
		seen[name] = true

		// The byte columns are easier to locate from the end because the
		// address column can contain spaces:
		//   ... Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll
		rx, err := strconv.ParseUint(fields[len(fields)-5], 10, 64)
		if err != nil {
			continue
		}
		tx, err := strconv.ParseUint(fields[len(fields)-2], 10, 64)
		if err != nil {
			continue
		}
		counters.RXBytes += rx
		counters.TXBytes += tx
	}
	if len(seen) == 0 {
		return Counters{}, fmt.Errorf("no non-loopback interfaces in netstat output")
	}
	return counters, nil
}
