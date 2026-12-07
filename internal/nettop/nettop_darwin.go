//go:build darwin

package nettop

import (
	"context"
	"encoding/csv"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const supported = true

func read(ctx context.Context) ([]Process, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "nettop",
		"-P", "-L", "1", "-x", "-n",
		"-J", "bytes_in,bytes_out",
	).Output()
	if err != nil {
		return nil, fmt.Errorf("nettop: %w", err)
	}
	return parse(string(out))
}

func parse(out string) ([]Process, error) {
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parse nettop: %w", err)
	}

	procs := make([]Process, 0, len(records))
	for _, record := range records {
		if len(record) < 3 || record[0] == "" {
			continue // header
		}
		name := record[0]
		dot := strings.LastIndexByte(name, '.')
		if dot <= 0 || dot == len(name)-1 {
			continue
		}
		pid, err := strconv.Atoi(name[dot+1:])
		if err != nil || pid <= 0 {
			continue
		}
		rx, err := strconv.ParseUint(strings.TrimSpace(record[1]), 10, 64)
		if err != nil {
			continue
		}
		tx, err := strconv.ParseUint(strings.TrimSpace(record[2]), 10, 64)
		if err != nil {
			continue
		}
		procs = append(procs, Process{
			Name:    name[:dot],
			PID:     pid,
			RXBytes: rx,
			TXBytes: tx,
		})
	}
	if len(procs) == 0 {
		return nil, fmt.Errorf("nettop returned no process rows")
	}
	return procs, nil
}
