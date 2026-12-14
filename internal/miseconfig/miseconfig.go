// Package miseconfig says where mise keeps its config, as mise reports it, so
// that macelium's mise paths follow MISE_CONFIG_DIR and XDG_CONFIG_HOME as
// mise does.
package miseconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dbaggott/macelium/internal/run"
)

var (
	mu    sync.Mutex
	asked = map[string]answer{}
)

type answer struct{ dir, failure string }

// timeout is how long mise has to say where its config folder is.
const timeout = 10 * time.Second

// Dir returns mise's config folder for the home folder home, asking mise
// once per process, and why mise couldn't be asked, or "". With no mise on
// PATH, or when mise can't be asked, it is ~/.config/mise, mise's default.
func Dir(home string) (dir, failure string) {
	mu.Lock()
	defer mu.Unlock()
	a, ok := asked[home]
	if !ok {
		a = doctor(home)
		asked[home] = a
	}
	return a.dir, a.failure
}

// LocalConfig is this Mac's own mise config, in Dir.
func LocalConfig(home string) string {
	dir, _ := Dir(home)
	return filepath.Join(dir, "config.local.toml")
}

// doctor asks `mise doctor` for its config folder, offline.
func doctor(home string) answer {
	fallback := filepath.Join(home, ".config", "mise")
	if !run.Lookable("mise") {
		return answer{dir: fallback}
	}
	var out, errs bytes.Buffer
	status, timedOut := run.Bounded(timeout, func(cmd *exec.Cmd) {
		cmd.Env = append(os.Environ(), "MISE_OFFLINE=1")
		cmd.Stdout, cmd.Stderr = &out, &errs
	}, "mise", "-C", home, "doctor", "--json")
	var report struct {
		Dirs struct {
			Config string `json:"config"`
		} `json:"dirs"`
	}
	if json.Unmarshal(out.Bytes(), &report) == nil && filepath.IsAbs(report.Dirs.Config) {
		return answer{dir: report.Dirs.Config}
	}
	why := "`mise doctor --json` named no config folder"
	switch {
	case timedOut:
		why = fmt.Sprintf("`mise doctor --json` did not answer within %s", timeout)
	case status != 0:
		why = run.Failure("mise doctor --json", strings.TrimSpace(errs.String()), status)
	}
	return answer{dir: fallback, failure: "Couldn't ask mise where its config folder is, so macelium used ~/.config/mise: " + why}
}
