//go:build darwin

package netrate

import "testing"

func TestParseNetstat(t *testing.T) {
	const sample = `Name       Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll
lo0        16384 <Link#1>                      100     0       1000      200     0       2000     0
en0        1500  <Link#5>    aa:bb:cc:dd:ee:ff   10     0       5000       20     0       6000     0
en0        1500  192.168.1.0 192.168.1.2         10     -       5000       20     -       6000     -
utun0      1380  <Link#9>                        1     0        300        1     0        400     0
`
	got, err := parseNetstat(sample)
	if err != nil {
		t.Fatal(err)
	}
	if got.RXBytes != 5300 || got.TXBytes != 6400 {
		t.Errorf("counters = %+v, want RX=5300 TX=6400", got)
	}
}

func TestParseNetstatNoInterfaces(t *testing.T) {
	const sample = `Name       Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll
lo0        16384 <Link#1>                      100     0       1000      200     0       2000     0
`
	if _, err := parseNetstat(sample); err == nil {
		t.Fatal("expected an error when only loopback is present")
	}
}
