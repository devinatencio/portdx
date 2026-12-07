//go:build linux

package netrate

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Read returns cumulative counters from /proc/net/dev, excluding loopback.
func Read() (Counters, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return Counters{}, err
	}
	defer f.Close()
	return parseProcNetDev(f)
}

func parseProcNetDev(r io.Reader) (Counters, error) {
	var out Counters
	scanner := bufio.NewScanner(r)
	seen := false
	for scanner.Scan() {
		line := scanner.Text()
		name, data, ok := strings.Cut(line, ":")
		if !ok {
			continue // header lines
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(data)
		if len(fields) < 9 {
			continue
		}
		rx, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		tx, err := strconv.ParseUint(fields[8], 10, 64)
		if err != nil {
			continue
		}
		out.RXBytes += rx
		out.TXBytes += tx
		seen = true
	}
	if err := scanner.Err(); err != nil {
		return Counters{}, err
	}
	if !seen {
		return Counters{}, fmt.Errorf("no non-loopback interfaces in /proc/net/dev")
	}
	return out, nil
}
