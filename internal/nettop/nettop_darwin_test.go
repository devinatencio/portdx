//go:build darwin

package nettop

import "testing"

func TestParse(t *testing.T) {
	const sample = `,bytes_in,bytes_out,
Spotify.17821,2074160,171059,
Spotify Helper.17845,114767,101945,
com.apple.WebKit.Networking.1799,634688,409038,
`
	got, err := parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("processes = %d, want 3", len(got))
	}
	if got[0] != (Process{Name: "Spotify", PID: 17821, RXBytes: 2074160, TXBytes: 171059}) {
		t.Errorf("first process = %+v", got[0])
	}
	if got[2].PID != 1799 || got[2].Name != "com.apple.WebKit.Networking" {
		t.Errorf("dotted process = %+v", got[2])
	}
}

func TestParseRejectsEmpty(t *testing.T) {
	if _, err := parse(",bytes_in,bytes_out,\n"); err == nil {
		t.Fatal("expected an error for an empty table")
	}
}
