// Package config reads portdx's optional JSON configuration file.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// File is the on-disk configuration.
type File struct {
	GeoIP GeoIP `json:"geoip"`
}

// GeoIP controls optional GeoIP enrichment. Enabled nil means "auto": use the
// databases if they are found and silently skip otherwise.
type GeoIP struct {
	Enabled *bool  `json:"enabled,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
	ASN     string `json:"asn,omitempty"`
}

// UnmarshalJSON accepts either a boolean shorthand or an object.
func (g *GeoIP) UnmarshalJSON(data []byte) error {
	switch strings.TrimSpace(string(data)) {
	case "true":
		enabled := true
		*g = GeoIP{Enabled: &enabled}
		return nil
	case "false":
		enabled := false
		*g = GeoIP{Enabled: &enabled}
		return nil
	}
	type alias GeoIP
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*g = GeoIP(a)
	return nil
}

// Path returns the configuration path from PORTDX_CONFIG, or the platform
// config directory.
func Path() (string, error) {
	if p := os.Getenv("PORTDX_CONFIG"); p != "" {
		return ExpandHome(p), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "portdx", "config.json"), nil
}

// Load reads the configuration. A missing default file is not an error; a
// missing explicitly requested file is.
func Load(path string, explicit bool) (File, string, error) {
	if path == "" {
		if env := os.Getenv("PORTDX_CONFIG"); env != "" {
			path = ExpandHome(env)
			explicit = true
		} else {
			p, err := Path()
			if err != nil {
				return File{}, "", err
			}
			path = p
		}
	}
	path = ExpandHome(path)

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && !explicit {
			return File{}, path, nil
		}
		return File{}, path, err
	}

	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}, path, fmt.Errorf("%s: %w", path, err)
	}
	return f, path, nil
}

// ExpandHome expands a leading ~ or ~/ using the user's home directory.
func ExpandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}
