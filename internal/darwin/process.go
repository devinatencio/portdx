package darwin

import (
	"fmt"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"time"

	"portdx/internal/model"
)

// ReadProcess resolves PID -> process details using ps(1).
func ReadProcess(pid int) (model.Process, error) {
	procs, err := readProcesses([]int{pid})
	if err != nil {
		return model.Process{}, err
	}
	p, ok := procs[pid]
	if !ok {
		return model.Process{}, fmt.Errorf("process %d not found", pid)
	}
	return p, nil
}

func readProcesses(pids []int) (map[int]model.Process, error) {
	out := make(map[int]model.Process)
	if len(pids) == 0 {
		return out, nil
	}
	ids := make([]string, len(pids))
	for i, pid := range pids {
		ids[i] = strconv.Itoa(pid)
	}
	data, err := exec.Command("ps", "-ww", "-o", "pid=,ppid=,uid=,etime=,command=", "-p", strings.Join(ids, ",")).Output()
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if p, ok := parsePSLine(line); ok {
			out[p.PID] = p
		}
	}
	return out, nil
}

func parsePSLine(line string) (model.Process, bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return model.Process{}, false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return model.Process{}, false
	}
	ppid, _ := strconv.Atoi(fields[1])
	uid64, _ := strconv.ParseUint(fields[2], 10, 32)
	uid := uint32(uid64)

	// The command is everything after the first four whitespace-separated
	// columns; it may itself contain spaces.
	idx := 0
	for i := 0; i < 4; i++ {
		for idx < len(line) && line[idx] == ' ' {
			idx++
		}
		for idx < len(line) && line[idx] != ' ' {
			idx++
		}
	}
	cmd := strings.TrimSpace(line[idx:])

	return model.Process{
		PID:   pid,
		PPID:  ppid,
		UID:   uid,
		User:  lookupUser(uid),
		Cmd:   cmd,
		Start: time.Now().Add(-parseElapsed(fields[3])),
	}, true
}

// parseElapsed parses ps etime, whose format is [[dd-]hh:]mm:ss.
func parseElapsed(s string) time.Duration {
	var days int
	if i := strings.IndexByte(s, '-'); i >= 0 {
		days, _ = strconv.Atoi(s[:i])
		s = s[i+1:]
	}
	parts := strings.Split(s, ":")
	var h, m, sec int
	switch len(parts) {
	case 3:
		h, _ = strconv.Atoi(parts[0])
		m, _ = strconv.Atoi(parts[1])
		sec, _ = strconv.Atoi(parts[2])
	case 2:
		m, _ = strconv.Atoi(parts[0])
		sec, _ = strconv.Atoi(parts[1])
	}
	return time.Duration(days)*24*time.Hour +
		time.Duration(h)*time.Hour +
		time.Duration(m)*time.Minute +
		time.Duration(sec)*time.Second
}

var userCache = map[uint32]string{}

func lookupUser(uid uint32) string {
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
