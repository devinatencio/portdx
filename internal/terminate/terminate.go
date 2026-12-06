// Package terminate implements the destructive part of portdx: turning a
// binding into target processes, checking that signaling them is safe, and
// sending a signal with a grace period before SIGKILL.
package terminate

import (
	"context"
	"fmt"
	"os"
	"syscall"
	"time"

	"portdx/internal/model"
	"portdx/internal/resolve"
)

// Target is one process to signal, plus any forwarding hint from its binding.
type Target struct {
	model.Process
	Hint string
}

// Collect returns the unique processes owning the given bindings.
func Collect(bindings []model.Binding) []Target {
	seen := make(map[int]bool)
	var out []Target
	for _, b := range bindings {
		for _, p := range b.Processes {
			if seen[p.PID] {
				continue
			}
			seen[p.PID] = true
			out = append(out, Target{Process: p, Hint: b.Hint})
		}
	}
	return out
}

// Check applies the safety rails shared by the CLI and TUI. PID 0/1 and
// portdx itself are always refused; root-owned processes are refused unless
// allowSystem is set and the caller is not already root.
func Check(targets []Target, allowSystem bool) error {
	self := os.Getpid()
	for _, t := range targets {
		switch {
		case t.PID <= 1:
			return fmt.Errorf("refusing to kill PID %d", t.PID)
		case t.PID == self:
			return fmt.Errorf("refusing to kill portdx itself (PID %d)", t.PID)
		case t.UID == 0 && os.Geteuid() != 0 && !allowSystem:
			return fmt.Errorf("refusing to kill system process %d (%s); use --force", t.PID, t.Cmd)
		}
	}
	return nil
}

// Signal verifies that each target still looks like the process that was
// listed (guarding against PID reuse), sends sig, waits up to timeout for the
// targets to exit, then SIGKILLs any survivors. tree signals the process group
// instead of the individual PID.
func Signal(ctx context.Context, targets []Target, sig syscall.Signal, timeout time.Duration, tree bool) error {
	for _, t := range targets {
		now, err := resolve.ReadProcess(t.PID)
		if err != nil || !sameProcess(t.Process, now) {
			return fmt.Errorf("PID %d changed identity; aborting", t.PID)
		}
	}

	for _, t := range targets {
		pid := t.PID
		if tree {
			if pgid, err := syscall.Getpgid(t.PID); err == nil && pgid != syscall.Getpgrp() {
				pid = -pgid
			}
		}
		if err := syscall.Kill(pid, sig); err != nil {
			return fmt.Errorf("signal %d: %w", t.PID, err)
		}
	}

	if sig == syscall.SIGKILL {
		return nil
	}

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if allGone(targets) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	for _, t := range targets {
		if processAlive(t.PID) {
			_ = syscall.Kill(t.PID, syscall.SIGKILL)
		}
	}
	return nil
}

func sameProcess(a, b model.Process) bool {
	if a.PID != b.PID {
		return false
	}
	if a.Start.IsZero() || b.Start.IsZero() {
		return true
	}
	d := a.Start.Sub(b.Start)
	if d < 0 {
		d = -d
	}
	// etime-derived start times have one-second granularity on macOS.
	return d < 2*time.Second
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func allGone(targets []Target) bool {
	for _, t := range targets {
		if processAlive(t.PID) {
			return false
		}
	}
	return true
}
