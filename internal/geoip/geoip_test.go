package geoip

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestDBRank(t *testing.T) {
	undated := dbRank("dbip-country-lite.mmdb")
	newer := dbRank("dbip-country-lite-2026-12.mmdb")
	older := dbRank("dbip-country-lite-2026-01.mmdb")
	if !(undated > newer && newer > older) {
		t.Errorf("ranks = undated %q, newer %q, older %q", undated, newer, older)
	}
}

func TestFindDBPrefersNewest(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"dbip-country-lite-2026-01.mmdb",
		"dbip-country-lite-2026-12.mmdb",
		"dbip-country-lite.mmdb",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := findDB([]string{dir}, countryPatterns)
	if filepath.Base(got) != "dbip-country-lite.mmdb" {
		t.Errorf("findDB = %q, want the undated file", got)
	}
}

func TestOpenWithoutDatabases(t *testing.T) {
	r, err := Open(Config{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if r != nil {
		r.Close()
		t.Fatal("resolver should be nil with no databases")
	}
}

func TestOpenInvalidDatabaseWarns(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dbip-country-lite.mmdb"), []byte("not an mmdb"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if r == nil {
		t.Fatal("resolver should retain the open warning")
	}
	defer r.Close()
	if len(r.Warnings) == 0 {
		t.Fatal("expected a warning for the invalid database")
	}
	if _, ok := r.Lookup(netip.MustParseAddr("8.8.8.8")); ok {
		t.Error("resolver with no readers returned data")
	}
}

func TestLookupSkipsPrivateAndNil(t *testing.T) {
	var r *Resolver
	if _, ok := r.Lookup(netip.MustParseAddr("8.8.8.8")); ok {
		t.Error("nil resolver returned data")
	}
	r = &Resolver{cache: make(map[netip.Addr]cached)}
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "::1", "169.254.1.1", "ff02::1"} {
		if _, ok := r.Lookup(netip.MustParseAddr(addr)); ok {
			t.Errorf("%s should be skipped", addr)
		}
	}
}

func TestSummary(t *testing.T) {
	var r *Resolver
	if got := r.Summary(); got != "none" {
		t.Errorf("nil summary = %q", got)
	}
	r = &Resolver{Sources: []string{"/a/dbip-city-lite.mmdb", "/b/dbip-asn-lite.mmdb"}}
	if got := r.Summary(); got != "dbip-city-lite.mmdb, dbip-asn-lite.mmdb" {
		t.Errorf("summary = %q", got)
	}
}
