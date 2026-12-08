package model

import "testing"

func TestShortCommand(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/usr/libexec/rapportd", "rapportd"},
		{"/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter", "ControlCenter"},
		{"/Applications/Studio by Spotify Labs.app/Contents/Resources/studio/node /Applications/Studio by Spotify Labs.app/Contents/Resources/app.asar", "Studio by Spotify Labs"},
		{"node /Users/dev/app/node_modules/.bin/vite --port 3000", "node"},
		{"docker-proxy -proto tcp -container-ip 172.17.0.2", "docker-proxy"},
		{"[kworker/0:1]", "[kworker/0:1]"},
		{`"/usr/bin/python3" -m http.server 8080`, "python3"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := ShortCommand(tc.in); got != tc.want {
			t.Errorf("ShortCommand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGeoShort(t *testing.T) {
	cases := []struct {
		geo  *Geo
		want string
	}{
		{&Geo{Country: "US", Org: "Google LLC", ASN: 396982}, "US · Google LLC"},
		{&Geo{Country: "US", ASN: 396982}, "US · AS396982"},
		{&Geo{Org: "Cloudflare, Inc."}, "Cloudflare, Inc."},
		{nil, ""},
	}
	for _, tc := range cases {
		if got := tc.geo.Short(); got != tc.want {
			t.Errorf("Short() = %q, want %q", got, tc.want)
		}
	}
}

func TestProcessDisplayName(t *testing.T) {
	p := Process{Cmd: "/Applications/Foo.app/Contents/MacOS/Foo --flag"}
	if got := p.DisplayName(); got != "Foo" {
		t.Errorf("DisplayName = %q, want Foo", got)
	}
}
