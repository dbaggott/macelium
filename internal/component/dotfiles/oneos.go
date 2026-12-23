package dotfiles

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// OS is an OS a target can be for, by its name.
type OS string

const (
	MacOS OS = "macOS"
	Linux OS = "Linux"
)

var thisOS = MacOS

// SetOS sets the OS whose targets this machine is given.
func SetOS(o OS) { thisOS = o }

// otherOS returns the OS this machine does not run.
func otherOS() OS {
	if thisOS == Linux {
		return MacOS
	}
	return Linux
}

// managedHere returns the targets, from the home directory, that chezmoi
// managed lists with filter, what it is to delete among them while that
// exists: those for this machine, and apart those left off it (osRules). It
// renders none. Every chezmoi call that renders, writes or runs targets is
// given its targets from here.
func managedHere(env *component.Env, filter ...string) (here, off []string, err error) {
	rules, err := readOSRules(env)
	if err != nil {
		return nil, nil, err
	}
	out, errs, status := chezmoi.Managed(filter...)
	if status != 0 {
		return nil, nil, errors.New(run.Failure(strings.Join(append([]string{"chezmoi managed"}, filter...), " "), errs, status))
	}
	for _, rel := range strings.Split(out, "\n") {
		switch {
		case rel == "":
		case rules.forOtherOS(rel):
			off = append(off, rel)
		default:
			here = append(here, rel)
		}
	}
	return here, off, nil
}

// inHome returns rels, paths from the home directory, as absolute paths.
func inHome(env *component.Env, rels []string) []string {
	targets := make([]string, len(rels))
	for i, rel := range rels {
		targets[i] = filepath.Join(env.Home, rel)
	}
	return targets
}
