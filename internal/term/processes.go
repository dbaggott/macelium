package term

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// ProcessTree returns every process as
// `ps -A -o pid=,ppid=,pgid=,stat=,comm=` lists them.
func ProcessTree() string {
	out, _ := exec.Command("ps", "-A", "-o", "pid=,ppid=,pgid=,stat=,comm=").Output()
	return string(out)
}

type process struct {
	pid, parent, group int
	stopped            bool
	name               string
}

// processes reads a process list, as ProcessTree gives it.
func processes(ps string) []process {
	var all []process
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		group, err3 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		all = append(all, process{pid, parent, group, f[3][0] == 'T', filepath.Base(strings.Join(f[4:], " "))})
	}
	return all
}

// below returns the processes below root.
func below(all []process, root int) []process {
	parent := map[int]int{}
	for _, p := range all {
		parent[p.pid] = p.parent
	}
	var found []process
	for _, p := range all {
		// The depth bounds a cycle that reused pids could make in the list.
		up, ok := p.parent, true
		for depth := 0; ok && depth < 100; depth++ {
			if up == root {
				found = append(found, p)
				break
			}
			up, ok = parent[up]
		}
	}
	return found
}

// PromptingSudo takes a process list, as ProcessTree gives it, and a pid,
// and returns the pid of a sudo below that pid with no child process, which
// is a sudo waiting for a password: one running a command waits for it as
// its child. It returns "" when there is none.
func PromptingSudo(ps string, root int) string {
	all := processes(ps)
	children := map[int]int{}
	for _, p := range all {
		children[p.parent]++
	}
	for _, p := range below(all, root) {
		if p.name == "sudo" && children[p.pid] == 0 {
			return strconv.Itoa(p.pid)
		}
	}
	return ""
}

// StoppedGroups takes a process list, as ProcessTree gives it, and a pid,
// and returns the process groups with a stopped process below that pid, other
// than the group the pid is in, and those processes' names, each once.
func StoppedGroups(ps string, root int) (groups []int, names []string) {
	all := processes(ps)
	own := 0
	for _, p := range all {
		if p.pid == root {
			own = p.group
		}
	}
	if own == 0 {
		return nil, nil
	}
	for _, p := range below(all, root) {
		if !p.stopped || p.group == own || p.group <= 1 {
			continue
		}
		if !slices.Contains(groups, p.group) {
			groups = append(groups, p.group)
		}
		if !slices.Contains(names, p.name) {
			names = append(names, p.name)
		}
	}
	return groups, names
}

// EndGroup ends a stopped process group, which gets the TERM only once it is
// continued.
func EndGroup(group int) {
	_ = unix.Kill(-group, unix.SIGTERM)
	_ = unix.Kill(-group, unix.SIGCONT)
}
