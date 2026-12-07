//go:build linux || darwin

// Package termsize reports the terminal window size without pulling in an
// external dependency.
package termsize

import (
	"os"
	"syscall"
	"unsafe"
)

type winsize struct {
	row    uint16
	col    uint16
	xpixel uint16
	ypixel uint16
}

// Size returns the terminal width and height for f. ok is false when f is not a
// terminal or the size cannot be read.
func Size(f *os.File) (width, height int, ok bool) {
	if f == nil {
		return 0, 0, false
	}
	ws := winsize{}
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		f.Fd(),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 || ws.col == 0 || ws.row == 0 {
		return 0, 0, false
	}
	return int(ws.col), int(ws.row), true
}
