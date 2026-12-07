//go:build !linux && !darwin

package termsize

import "os"

// Size is unavailable outside Linux and macOS.
func Size(*os.File) (width, height int, ok bool) {
	return 0, 0, false
}
