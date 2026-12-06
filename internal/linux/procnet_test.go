package linux

import (
	"testing"

	"portdx/internal/model"
)

func TestParseProcNetLineV4(t *testing.T) {
	line := "  0: 0100007F:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 123456 1 0000000000000000 100 0 0 10 0"

	got, err := parseProcNetLine(line, model.TCP, model.V4)
	if err != nil {
		t.Fatalf("parseProcNetLine: %v", err)
	}
	if got.Local.IP.String() != "127.0.0.1" {
		t.Errorf("local IP = %s, want 127.0.0.1", got.Local.IP)
	}
	if got.Local.Port != 3000 {
		t.Errorf("local port = %d, want 3000", got.Local.Port)
	}
	if got.State != model.Listen {
		t.Errorf("state = %s, want LISTEN", got.State)
	}
	if got.Inode != 123456 {
		t.Errorf("inode = %d, want 123456", got.Inode)
	}
	if !got.UIDSet || got.UID != 1000 {
		t.Errorf("uid = %d (set=%v), want 1000", got.UID, got.UIDSet)
	}
}

func TestParseProcNetLineV6(t *testing.T) {
	// ::1:8080
	line := "  0: 00000000000000000000000001000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 42 1 0000000000000000 100 0 0 10 0"

	got, err := parseProcNetLine(line, model.TCP, model.V6)
	if err != nil {
		t.Fatalf("parseProcNetLine: %v", err)
	}
	if got.Local.IP.String() != "::1" {
		t.Errorf("local IP = %s, want ::1", got.Local.IP)
	}
	if got.Local.Port != 8080 {
		t.Errorf("local port = %d, want 8080", got.Local.Port)
	}
}

func TestParseProcNetLineTimeWait(t *testing.T) {
	// TIME_WAIT rows carry inode 0, i.e. no owning process.
	line := "  1: 0100007F:0BB8 0100007F:9C40 06 00000000:00000000 00:00000000 00000000  1000        0 0 1 0000000000000000 100 0 0 10 0"

	got, err := parseProcNetLine(line, model.TCP, model.V4)
	if err != nil {
		t.Fatalf("parseProcNetLine: %v", err)
	}
	if got.State != model.TimeWait {
		t.Errorf("state = %s, want TIME_WAIT", got.State)
	}
	if got.Inode != 0 {
		t.Errorf("inode = %d, want 0", got.Inode)
	}
}

func TestParseHexAddr4(t *testing.T) {
	got, err := parseHexAddr4("0100007F")
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "127.0.0.1" {
		t.Errorf("got %s", got)
	}
}

func TestParseHexAddr16(t *testing.T) {
	got, err := parseHexAddr16("00000000000000000000000001000000")
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "::1" {
		t.Errorf("got %s", got)
	}
}

func TestParseProcNetLineRejectsShortRow(t *testing.T) {
	if _, err := parseProcNetLine("0: 0100007F:0BB8", model.TCP, model.V4); err == nil {
		t.Fatal("expected an error for a short row")
	}
}
