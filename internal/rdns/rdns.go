// Package rdns resolves remote IP addresses to PTR hostnames.
//
// Lookups are bounded by a timeout, run concurrently, and are cached for the
// life of the resolver so live views do not query the same address every
// refresh. PTR data is informational: it is controlled by the remote network
// and must not be treated as trusted identity.
package rdns

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// DefaultTimeout bounds one PTR query.
	DefaultTimeout = 750 * time.Millisecond

	positiveTTL = 10 * time.Minute
	negativeTTL = time.Minute
	maxWorkers  = 6
)

type lookupFunc func(context.Context, string) ([]string, error)

type cacheEntry struct {
	host    string
	expires time.Time
}

// Resolver performs reverse DNS lookups with a small in-memory cache.
type Resolver struct {
	timeout time.Duration
	lookup  lookupFunc
	now     func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// New returns a resolver with the given per-query timeout. A non-positive
// timeout uses DefaultTimeout.
func New(timeout time.Duration) *Resolver {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Resolver{
		timeout: timeout,
		lookup:  net.DefaultResolver.LookupAddr,
		now:     time.Now,
		cache:   make(map[string]cacheEntry),
	}
}

// LookupAll resolves each address and returns a map keyed by address string.
// If a name cannot be resolved the value is empty. Duplicate addresses are
// queried once. Results, including negative results, are cached.
func (r *Resolver) LookupAll(ctx context.Context, addrs []netip.Addr) map[string]string {
	out := make(map[string]string)
	type job struct {
		key  string
		addr netip.Addr
	}

	var jobs []job
	seen := make(map[string]bool, len(addrs))
	r.mu.Lock()
	now := r.now()
	for _, addr := range addrs {
		if !addr.IsValid() {
			continue
		}
		key := addr.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		if entry, ok := r.cache[key]; ok && now.Before(entry.expires) {
			out[key] = entry.host
			continue
		}
		jobs = append(jobs, job{key: key, addr: addr})
	}
	r.mu.Unlock()

	if len(jobs) == 0 {
		return out
	}

	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, j := range jobs {
		j := j
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			host := r.lookupOne(ctx, j.addr)
			mu.Lock()
			out[j.key] = host
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func (r *Resolver) lookupOne(ctx context.Context, addr netip.Addr) string {
	qctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	names, err := r.lookup(qctx, addr.String())
	host := ""
	if err == nil {
		host = cleanNames(names)
	}

	// Do not populate the cache when the caller itself was cancelled (for
	// example the TUI exited); a timeout from our own deadline is a genuine
	// negative result for this session.
	if ctx.Err() == nil {
		ttl := positiveTTL
		if host == "" {
			ttl = negativeTTL
		}
		r.mu.Lock()
		r.cache[addr.String()] = cacheEntry{host: host, expires: r.now().Add(ttl)}
		r.mu.Unlock()
	}
	return host
}

func cleanNames(names []string) string {
	for _, name := range names {
		name = strings.TrimSuffix(strings.TrimSpace(name), ".")
		name = strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) && !unicode.IsSpace(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, name)
		if name != "" {
			return name
		}
	}
	return ""
}
