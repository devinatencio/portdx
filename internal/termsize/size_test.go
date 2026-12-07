//go:build linux || darwin

package termsize

import (
	"os"
	"testing"
)

func TestSizeRejectsNonTerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	if _, _, ok := Size(r); ok {
		t.Error("pipe reported as a terminal")
	}
}
