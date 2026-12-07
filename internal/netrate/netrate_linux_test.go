//go:build linux

package netrate

import (
	"strings"
	"testing"
)

func TestParseProcNetDev(t *testing.T) {
	const sample = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 100 1 0 0 0 0 0 0 200 1 0 0 0 0 0 0
  eth0: 1000 2 0 0 0 0 0 0 5000 2 0 0 0 0 0 0
wlan0: 300 4 0 0 0 0 0 0 700 4 0 0 0 0 0 0
`
	got, err := parseProcNetDev(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got.RXBytes != 1300 || got.TXBytes != 5700 {
		t.Errorf("counters = %+v, want RX=1300 TX=5700", got)
	}
}

func TestParseProcNetDevNoInterfaces(t *testing.T) {
	if _, err := parseProcNetDev(strings.NewReader("header\n    lo: 1 0 0 0 0 0 0 0 2 0 0 0 0 0 0 0\n")); err == nil {
		t.Fatal("expected an error when only loopback is present")
	}
}
