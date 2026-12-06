package rdns

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookupAllCachesPositiveAndNegative(t *testing.T) {
	var calls atomic.Int32
	r := New(50 * time.Millisecond)
	r.lookup = func(_ context.Context, addr string) ([]string, error) {
		calls.Add(1)
		if addr == "192.0.2.1" {
			return []string{"Host.Example."}, nil
		}
		return nil, errors.New("no PTR")
	}

	addrs := []netip.Addr{
		netip.MustParseAddr("192.0.2.1"),
		netip.MustParseAddr("192.0.2.2"),
		netip.MustParseAddr("192.0.2.1"), // duplicate, should not query twice
	}
	got := r.LookupAll(context.Background(), addrs)
	if got["192.0.2.1"] != "host.example" {
		t.Errorf("positive = %q, want host.example", got["192.0.2.1"])
	}
	if got["192.0.2.2"] != "" {
		t.Errorf("negative = %q, want empty", got["192.0.2.2"])
	}
	if calls.Load() != 2 {
		t.Fatalf("lookup calls = %d, want 2", calls.Load())
	}

	got = r.LookupAll(context.Background(), addrs)
	if calls.Load() != 2 {
		t.Fatalf("cached lookup calls = %d, want 2", calls.Load())
	}
	if got["192.0.2.1"] != "host.example" {
		t.Errorf("cached positive = %q, want host.example", got["192.0.2.1"])
	}
}

func TestLookupAllDoesNotCacheCancelledContext(t *testing.T) {
	var calls atomic.Int32
	r := New(time.Second)
	r.lookup = func(ctx context.Context, _ string) ([]string, error) {
		calls.Add(1)
		<-ctx.Done()
		return nil, ctx.Err()
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := r.LookupAll(ctx, []netip.Addr{netip.MustParseAddr("198.51.100.1")})
	if got["198.51.100.1"] != "" {
		t.Errorf("cancelled lookup = %q, want empty", got["198.51.100.1"])
	}

	r.lookup = func(_ context.Context, _ string) ([]string, error) {
		calls.Add(1)
		return []string{"retry.example"}, nil
	}
	got = r.LookupAll(context.Background(), []netip.Addr{netip.MustParseAddr("198.51.100.1")})
	if got["198.51.100.1"] != "retry.example" {
		t.Errorf("retry = %q, want retry.example", got["198.51.100.1"])
	}
	if calls.Load() != 2 {
		t.Errorf("lookup calls = %d, want 2", calls.Load())
	}
}

func TestCleanNames(t *testing.T) {
	got := cleanNames([]string{"", " Example.COM. "})
	if got != "example.com" {
		t.Errorf("cleanNames = %q, want example.com", got)
	}
	if got := cleanNames([]string{"bad\nname"}); got != "badname" {
		t.Errorf("control characters not stripped: %q", got)
	}
}
