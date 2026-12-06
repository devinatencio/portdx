package linux

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"portdx/internal/model"
)

// userHZ is the userspace tick rate used by /proc. It is fixed at 100 by the
// kernel's userspace ABI, regardless of CONFIG_HZ.
const userHZ = 100

var (
	btimeOnce sync.Once
	btimeVal  int64
	btimeOK   bool

	userMu    sync.Mutex
	userCache = map[uint32]string{}
)

func bootTime() (int64, bool) {
	btimeOnce.Do(func() {
		data, err := os.ReadFile("/proc/stat")
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "btime ") {
				continue
			}
			v, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
			if err == nil {
				btimeVal, btimeOK = v, true
			}
			return
		}
	})
	return btimeVal, btimeOK
}

// ReadProcess resolves PID -> process details using /proc.
func ReadProcess(pid int) (model.Process, error) {
	p := model.Process{PID: pid}
	if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err != nil {
		return p, err
	}

	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid)); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			switch {
			case strings.HasPrefix(line, "PPid:"):
				if f := strings.Fields(line); len(f) >= 2 {
					if v, err := strconv.Atoi(f[1]); err == nil {
						p.PPID = v
					}
				}
			case strings.HasPrefix(line, "Uid:"):
				if f := strings.Fields(line); len(f) >= 2 {
					if v, err := strconv.ParseUint(f[1], 10, 32); err == nil {
						p.UID = uint32(v)
					}
				}
			}
		}
	}

	p.Cmd = readCmdline(pid)
	p.Start = readStartTime(pid)
	p.User = lookupUser(p.UID)
	if cwd, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid)); err == nil {
		p.Cwd = cwd
	}
	return p, nil
}

func readCmdline(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || len(data) == 0 {
		// Kernel threads and zombies have an empty cmdline.
		comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
		if name := strings.TrimSpace(string(comm)); name != "" {
			return "[" + name + "]"
		}
		return ""
	}
	parts := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
	return strings.Join(parts, " ")
}

func readStartTime(pid int) time.Time {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}
	}
	s := string(data)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+1 >= len(s) {
		return time.Time{}
	}
	fields := strings.Fields(s[i+1:])
	// After the comm field, fields[0] is stat field 3 (state), so stat field
	// 22 (starttime) lives at index 19.
	const startTimeField = 22
	idx := startTimeField - 3
	if len(fields) <= idx {
		return time.Time{}
	}
	ticks, err := strconv.ParseUint(fields[idx], 10, 64)
	if err != nil {
		return time.Time{}
	}
	btime, ok := bootTime()
	if !ok {
		return time.Time{}
	}
	return time.Unix(btime, 0).Add(time.Duration(ticks) * (time.Second / userHZ))
}

func lookupUser(uid uint32) string {
	userMu.Lock()
	defer userMu.Unlock()
	if name, ok := userCache[uid]; ok {
		return name
	}
	name := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(name); err == nil {
		name = u.Username
	}
	userCache[uid] = name
	return name
}
