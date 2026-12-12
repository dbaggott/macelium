package dotfiles

import (
	"errors"
	"os"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// RecordSync checks the fact the sync record holds of every target chezmoi
// applies for macelium, or with only, of those at or under one of only, and
// writes the record. A target this Mac has that matches what the state repo
// gives it is synced at the checkout's commit now, with its hash. One gone
// from this Mac that the state repo no longer gives it has no entry. Any other
// keeps its entry: it was edited on one side or the other since.
//
// It is run after macelium's own changes to either side: at the end of
// resolve's and setup's Apply, and by history restore.
func RecordSync(env *component.Env, only ...string) error {
	if env.Repo == "" || env.StateDir == "" {
		return nil
	}
	head, errs, status := run.Split("git", "-C", env.Repo, "rev-parse", "HEAD")
	if status != 0 {
		return errors.New(run.Failure("git rev-parse HEAD", errs, status))
	}
	managed, err := managedTargets(env, onlyFiles)
	if err != nil {
		return err
	}
	in := func(path string) bool {
		if len(only) == 0 {
			return true
		}
		path = paths.Comparable(path, false)
		for _, o := range only {
			if o = paths.Comparable(o, false); path == o || strings.HasPrefix(path, o+"/") {
				return true
			}
		}
		return false
	}
	var checked []string
	gives := map[string]bool{}
	for _, target := range managed {
		gives[paths.Comparable(target, false)] = true
		if in(target) && !env.NeverShared.Has(target) {
			checked = append(checked, target)
		}
	}
	_, differs, unknown := statuses(env, onlyFiles, checked)
	record := syncrecord.Read(env.StateDir)
	for _, target := range checked {
		if differs[target] != "" || unknown[target] != "" {
			continue
		}
		if hash, ok := syncrecord.Hash(target); ok {
			record.Set(target, syncrecord.Entry{Commit: strings.TrimSpace(head), Hash: hash})
		}
	}
	for _, path := range record.Paths() {
		if !in(path) || gives[paths.Comparable(path, false)] {
			continue
		}
		// A folder has no content of its own to keep: its files are dropped.
		if info, err := os.Lstat(path); err != nil || info.IsDir() {
			record.Delete(path)
		}
	}
	return record.Write(env.StateDir)
}
