package service

import (
	"errors"
	"sort"
	"strings"

	"github.com/shirou/gopsutil/v3/process"
)

type Process struct {
	Name       string `json:"name"`
	Pid        int32  `json:"pid"`
	PPid       int32  `json:"ppid,omitempty"`
	Exe        string `json:"exe,omitempty"`
	Username   string `json:"username,omitempty"`
	CmdLine    string `json:"cmdline,omitempty"`
	CreateTime int64  `json:"createTime,omitempty"` // unix seconds
	Memory     uint64 `json:"memory,omitempty"`     // RSS bytes
}

// ListProcesses returns all running processes, sorted by name then pid.
// Per-process lookup failures are tolerated so one inaccessible process
// does not hide the rest of the list.
func ListProcesses() ([]Process, error) {
	procs, err := process.Processes()
	if err != nil {
		return nil, err
	}

	result := make([]Process, 0, len(procs))
	for _, p := range procs {
		if p == nil {
			continue
		}
		item := Process{Pid: p.Pid}

		if name, err := p.Name(); err == nil {
			item.Name = name
		} else {
			item.Name = `<Unknown>`
		}
		if ppid, err := p.Ppid(); err == nil {
			item.PPid = ppid
		}
		if exe, err := p.Exe(); err == nil {
			item.Exe = exe
		}
		if user, err := p.Username(); err == nil {
			item.Username = user
		}
		if cmd, err := p.Cmdline(); err == nil {
			item.CmdLine = cmd
		}
		if ct, err := p.CreateTime(); err == nil && ct > 0 {
			item.CreateTime = ct / 1000
		}
		if mem, err := p.MemoryInfo(); err == nil && mem != nil {
			item.Memory = mem.RSS
		}

		result = append(result, item)
	}

	sort.Slice(result, func(i, j int) bool {
		a := strings.ToLower(result[i].Name)
		b := strings.ToLower(result[j].Name)
		if a == b {
			return result[i].Pid < result[j].Pid
		}
		return a < b
	})

	return result, nil
}

// KillProcess terminates a single process by PID.
// Returns nil when the process is already gone.
func KillProcess(pid int32) error {
	if pid <= 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}

	p, err := process.NewProcess(pid)
	if err != nil {
		if errors.Is(err, process.ErrorProcessNotRunning) {
			return nil
		}
		return err
	}

	running, err := p.IsRunning()
	if err == nil && !running {
		return nil
	}

	if err := p.Kill(); err != nil {
		// Process may have exited between checks.
		if running, rerr := p.IsRunning(); rerr == nil && !running {
			return nil
		}
		return err
	}
	return nil
}

// KillProcessTree kills the given process and all of its descendants.
// Children are terminated first to avoid re-parenting surprises.
func KillProcessTree(pid int32) error {
	if pid <= 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}

	root, err := process.NewProcess(pid)
	if err != nil {
		if errors.Is(err, process.ErrorProcessNotRunning) {
			return nil
		}
		return err
	}

	// BFS to collect descendants without recursion (avoids deep-tree stack issues
	// and protects against cycles via visited set).
	visited := map[int32]struct{}{pid: {}}
	order := make([]int32, 0, 8)
	queue := []*process.Process{root}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		children, cerr := cur.Children()
		if cerr != nil {
			continue
		}
		for _, child := range children {
			if child == nil {
				continue
			}
			if _, seen := visited[child.Pid]; seen {
				continue
			}
			visited[child.Pid] = struct{}{}
			order = append(order, child.Pid)
			queue = append(queue, child)
		}
	}

	// Kill leaves first, then root.
	for i := len(order) - 1; i >= 0; i-- {
		_ = KillProcess(order[i])
	}
	return KillProcess(pid)
}