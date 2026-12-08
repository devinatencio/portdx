// Package geoip provides optional IP geolocation from DB-IP Lite or GeoLite2
// MMDB files. Missing databases are not an error; the resolver simply reports
// no data.
package geoip

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/oschwald/maxminddb-golang"

	"portdx/internal/config"
	"portdx/internal/model"
)

// Config selects the databases. Empty values trigger discovery in Dir or the
// default search path.
type Config struct {
	Dir     string
	Country string
	City    string
	ASN     string
}

// Resolver holds the opened MMDB readers. It is safe for concurrent use.
type Resolver struct {
	country *maxminddb.Reader
	city    *maxminddb.Reader
	asn     *maxminddb.Reader

	mu    sync.Mutex
	cache map[netip.Addr]cached

	Sources  []string
	Warnings []string
}

type cached struct {
	geo model.Geo
	ok  bool
}

var (
	countryPatterns = []string{"dbip-country-lite-*.mmdb", "dbip-country-*.mmdb", "GeoLite2-Country.mmdb"}
	cityPatterns    = []string{"dbip-city-lite-*.mmdb", "dbip-city-*.mmdb", "GeoLite2-City.mmdb"}
	asnPatterns     = []string{"dbip-asn-lite-*.mmdb", "dbip-asn-*.mmdb", "GeoLite2-ASN.mmdb"}
	datePattern     = regexp.MustCompile(`(\d{4})-(\d{2})`)
)

// Open discovers and opens the configured databases. It returns nil, nil when
// no databases are found, which leaves GeoIP silently disabled.
func Open(cfg Config) (*Resolver, error) {
	dirs := searchDirs(cfg.Dir)
	r := &Resolver{cache: make(map[netip.Addr]cached)}

	open := func(kind, explicit string, patterns []string, target **maxminddb.Reader) {
		path := ""
		explicit = config.ExpandHome(explicit)
		if explicit != "" {
			path = explicit
		} else {
			path = findDB(dirs, patterns)
		}
		if path == "" {
			return
		}
		reader, err := maxminddb.Open(path)
		if err != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s database %s: %v", kind, path, err))
			return
		}
		*target = reader
		r.Sources = append(r.Sources, path)
	}

	open("country", cfg.Country, countryPatterns, &r.country)
	open("city", cfg.City, cityPatterns, &r.city)
	open("asn", cfg.ASN, asnPatterns, &r.asn)

	if r.country == nil && r.city == nil && r.asn == nil {
		if len(r.Warnings) > 0 {
			return r, nil // keep warnings for --debug; Lookup returns false
		}
		return nil, nil
	}
	return r, nil
}

// Close releases the memory-mapped databases.
func (r *Resolver) Close() error {
	if r == nil {
		return nil
	}
	var first error
	for _, reader := range []*maxminddb.Reader{r.country, r.city, r.asn} {
		if reader == nil {
			continue
		}
		if err := reader.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Lookup returns GeoIP data for addr. Private, loopback, link-local, multicast,
// and unspecified addresses are skipped.
func (r *Resolver) Lookup(addr netip.Addr) (model.Geo, bool) {
	if r == nil || !usableAddr(addr) {
		return model.Geo{}, false
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}

	r.mu.Lock()
	if got, ok := r.cache[addr]; ok {
		r.mu.Unlock()
		return got.geo, got.ok
	}
	r.mu.Unlock()

	ip := net.IP(addr.AsSlice())
	var geo model.Geo

	if r.city != nil {
		var rec cityRecord
		if err := r.city.Lookup(ip, &rec); err == nil {
			fillCountry(&geo, rec.Country, rec.RegisteredCountry, rec.CountryName)
			if names := rec.City.Names; names["en"] != "" {
				geo.City = names["en"]
			}
			if len(rec.Subdivisions) > 0 {
				geo.Region = rec.Subdivisions[0].ISOCode
			}
			if geo.Region == "" {
				geo.Region = rec.Region
			}
			if rec.Location.Latitude != 0 || rec.Location.Longitude != 0 {
				geo.Latitude = rec.Location.Latitude
				geo.Longitude = rec.Location.Longitude
			} else {
				geo.Latitude = rec.Latitude
				geo.Longitude = rec.Longitude
			}
		}
	}

	if geo.Country == "" && r.country != nil {
		var rec countryRecord
		if err := r.country.Lookup(ip, &rec); err == nil {
			fillCountry(&geo, rec.Country, rec.RegisteredCountry, rec.CountryName)
		}
	}

	if r.asn != nil {
		var rec asnRecord
		if err := r.asn.Lookup(ip, &rec); err == nil {
			geo.ASN = rec.ASN
			geo.Org = rec.Org
		}
	}

	ok := geo != (model.Geo{})
	r.mu.Lock()
	r.cache[addr] = cached{geo: geo, ok: ok}
	r.mu.Unlock()
	return geo, ok
}

func usableAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	return !addr.IsUnspecified() &&
		!addr.IsLoopback() &&
		!addr.IsPrivate() &&
		!addr.IsLinkLocalUnicast() &&
		!addr.IsMulticast()
}

type countryRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"registered_country"`
	CountryName string `maxminddb:"country_name"`
}

type cityRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"registered_country"`
	CountryName string `maxminddb:"country_name"`
	City        struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Subdivisions []struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	Region   string `maxminddb:"region"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
	Latitude  float64 `maxminddb:"latitude"`
	Longitude float64 `maxminddb:"longitude"`
}

type asnRecord struct {
	ASN uint   `maxminddb:"autonomous_system_number"`
	Org string `maxminddb:"autonomous_system_organization"`
}

func fillCountry(geo *model.Geo, country, registered struct {
	ISOCode string            `maxminddb:"iso_code"`
	Names   map[string]string `maxminddb:"names"`
}, countryName string) {
	if country.ISOCode != "" {
		geo.Country = country.ISOCode
		geo.CountryName = country.Names["en"]
	}
	if geo.Country == "" && registered.ISOCode != "" {
		geo.Country = registered.ISOCode
		geo.CountryName = registered.Names["en"]
	}
	if geo.CountryName == "" {
		geo.CountryName = countryName
	}
}

func searchDirs(override string) []string {
	if override != "" {
		return []string{config.ExpandHome(override)}
	}
	if env := os.Getenv("PORTDX_GEOIP_DIR"); env != "" {
		return []string{config.ExpandHome(env)}
	}
	var dirs []string
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "portdx", "geoip"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs,
			filepath.Join(home, ".local", "share", "portdx", "geoip"),
			filepath.Join(home, ".config", "portdx", "geoip"),
		)
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(cfg, "portdx", "geoip"))
	}
	dirs = append(dirs,
		"/opt/homebrew/var/portdx/geoip",
		"/usr/local/var/portdx/geoip",
		"/usr/share/portdx/geoip",
		"/var/lib/portdx/geoip",
		"/usr/share/GeoIP",
		"/var/lib/GeoIP",
	)
	return dedupe(dirs)
}

func findDB(dirs, patterns []string) string {
	var candidates []string
	for _, dir := range dirs {
		for _, pattern := range patterns {
			matches, _ := filepath.Glob(filepath.Join(dir, pattern))
			candidates = append(candidates, matches...)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return dbRank(candidates[i]) > dbRank(candidates[j])
	})
	return candidates[0]
}

// dbRank prefers undated files, then the newest dated file.
func dbRank(path string) string {
	name := filepath.Base(path)
	if m := datePattern.FindStringSubmatch(name); m != nil {
		year, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[2])
		return fmt.Sprintf("0-%04d-%02d-%s", year, month, name)
	}
	return "1-9999-99-" + name
}

func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// Summary returns a short human-readable list of loaded databases.
func (r *Resolver) Summary() string {
	if r == nil || len(r.Sources) == 0 {
		return "none"
	}
	names := make([]string, 0, len(r.Sources))
	for _, path := range r.Sources {
		names = append(names, filepath.Base(path))
	}
	return strings.Join(names, ", ")
}
