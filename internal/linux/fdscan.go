package linux

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const socketPrefix = "socket:["

// ScanOwners maps a socket inode to the PIDs that hold it. This is the
// expensive half of the Linux backend: for every process we walk its fd table
// and resolve each "socket:[inode]" symlink. The kernel does not expose a
// direct socket->PID map, so this is genuinely how lsof/ss do it too.
func ScanOwners() (map[uint64][]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	owners := make(map[uint64][]int)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || !entry.IsDir() {
			continue // /proc has non-PID entries too
		}

		fdDir := filepath.Join("/proc", entry.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue // permission denied or process exited mid-scan
		}

		seen := make(map[uint64]bool)
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if !strings.HasPrefix(target, socketPrefix) || !strings.HasSuffix(target, "]") {
				continue
			}
			inode, err := strconv.ParseUint(target[len(socketPrefix):len(target)-1], 10, 64)
			if err != nil || seen[inode] {
				continue
			}
			seen[inode] = true
			owners[inode] = append(owners[inode], pid)
		}
	}
	return owners, nil
}
