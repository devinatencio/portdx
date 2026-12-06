package terminate

import (
	"os"
	"testing"
	"time"

	"portdx/internal/model"
)

func TestCollectDedupesAndKeepsHint(t *testing.T) {
	out := Collect([]model.Binding{
		{Hint: "forwarded", Processes: []model.Process{{PID: 1}, {PID: 2}}},
		{Processes: []model.Process{{PID: 1}}},
	})
	if len(out) != 2 {
		t.Fatalf("got %d targets, want 2", len(out))
	}
	if out[0].PID != 1 || out[1].PID != 2 {
		t.Errorf("targets = %d,%d; want 1,2", out[0].PID, out[1].PID)
	}
	if out[0].Hint != "forwarded" {
		t.Errorf("hint = %q, want forwarded", out[0].Hint)
	}
}

func TestCheckRefusesInit(t *testing.T) {
	if err := Check([]Target{{Process: model.Process{PID: 1}}}, false); err == nil {
		t.Fatal("expected PID 1 to be refused")
	}
}

func TestCheckRefusesSelf(t *testing.T) {
	if err := Check([]Target{{Process: model.Process{PID: os.Getpid()}}}, false); err == nil {
		t.Fatal("expected the current process to be refused")
	}
}

func TestCheckAllowsUserProcess(t *testing.T) {
	target := Target{Process: model.Process{PID: 999999, UID: 501, Cmd: "node"}}
	if err := Check([]Target{target}, false); err != nil {
		t.Fatalf("Check: %v", err)
	}
}

func TestSameProcess(t *testing.T) {
	now := time.Now()
	base := model.Process{PID: 42, Start: now}
	cases := []struct {
		name string
		a, b model.Process
		want bool
	}{
		{"same", base, base, true},
		{"different pid", base, model.Process{PID: 43, Start: now}, false},
		{"within tolerance", base, model.Process{PID: 42, Start: now.Add(time.Second)}, true},
		{"reused", base, model.Process{PID: 42, Start: now.Add(10 * time.Second)}, false},
		{"unknown start", base, model.Process{PID: 42}, true},
	}
	for _, tc := range cases {
		if got := sameProcess(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: sameProcess = %v, want %v", tc.name, got, tc.want)
		}
	}
}
