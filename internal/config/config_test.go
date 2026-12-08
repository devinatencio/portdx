package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGeoIPShorthand(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		enabled bool
	}{
		{`{"geoip": true}`, true},
		{`{"geoip": false}`, false},
	} {
		var f File
		if err := json.Unmarshal([]byte(tc.raw), &f); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.raw, err)
		}
		if f.GeoIP.Enabled == nil || *f.GeoIP.Enabled != tc.enabled {
			t.Errorf("%s enabled = %v, want %v", tc.raw, f.GeoIP.Enabled, tc.enabled)
		}
	}
}

func TestGeoIPObject(t *testing.T) {
	var f File
	raw := `{"geoip":{"enabled":true,"dir":"/tmp/geoip","country":"c.mmdb"}}`
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatal(err)
	}
	if f.GeoIP.Enabled == nil || !*f.GeoIP.Enabled {
		t.Error("enabled not set")
	}
	if f.GeoIP.Dir != "/tmp/geoip" || f.GeoIP.Country != "c.mmdb" {
		t.Errorf("geoip = %+v", f.GeoIP)
	}
}

func TestLoadMissingDefaultIsFine(t *testing.T) {
	f, path, err := Load(filepath.Join(t.TempDir(), "missing.json"), false)
	if err != nil {
		t.Fatal(err)
	}
	if path == "" {
		t.Error("path is empty")
	}
	if f.GeoIP.Enabled != nil {
		t.Errorf("enabled = %v, want nil", f.GeoIP.Enabled)
	}
}

func TestLoadMissingExplicitFails(t *testing.T) {
	if _, _, err := Load(filepath.Join(t.TempDir(), "missing.json"), true); err == nil {
		t.Fatal("expected an error for an explicit missing config")
	}
}

func TestLoadEnvMissingFails(t *testing.T) {
	t.Setenv("PORTDX_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	if _, _, err := Load("", false); err == nil {
		t.Fatal("expected an error for a missing PORTDX_CONFIG file")
	}
}

func TestLoadObject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"geoip":{"enabled":false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f, _, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if f.GeoIP.Enabled == nil || *f.GeoIP.Enabled {
		t.Errorf("enabled = %v, want false", f.GeoIP.Enabled)
	}
}

func TestExpandHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	if got := ExpandHome("~/geoip"); got != filepath.Join(home, "geoip") {
		t.Errorf("ExpandHome = %q", got)
	}
	if got := ExpandHome("/absolute"); got != "/absolute" {
		t.Errorf("ExpandHome absolute = %q", got)
	}
}
