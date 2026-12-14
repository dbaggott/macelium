// Package miseconfig says where mise keeps its config, as mise reports it, so
// that macelium's mise paths follow MISE_CONFIG_DIR and XDG_CONFIG_HOME as
// mise does.
package miseconfig

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/dbaggott/macelium/internal/run"
)

var (
	mu    sync.Mutex
	asked = map[string]answer{}
)

type answer struct{ dir, failure string }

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
	cmd := run.Command("mise", "-C", home, "doctor", "--json")
	cmd.Env = append(os.Environ(), "MISE_OFFLINE=1")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	// mise doctor exits non-zero for a problem it reports, with its answer
	// printed, so the answer decides.
	err := cmd.Run()
	var report struct {
		Dirs struct {
			Config string `json:"config"`
		} `json:"dirs"`
	}
	if json.Unmarshal(out.Bytes(), &report) == nil && filepath.IsAbs(report.Dirs.Config) {
		return answer{dir: report.Dirs.Config}
	}
	why := "`mise doctor --json` named no config folder"
	if err != nil {
		why = run.Failure("mise doctor --json", strings.TrimSpace(errs.String()), run.Status(err))
	}
	return answer{dir: fallback, failure: "Couldn't ask mise where its config folder is, so macelium used ~/.config/mise: " + why}
}
