package dotfiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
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
	_, differs, unknown, shared := statuses(env, onlyFiles, checked)
	var links []string
	linked := map[string]fileTarget{}
	for _, target := range checked {
		if differs[target] != "" || unknown[target] != "" || shared != "" {
			continue
		}
		if ft, err := readFileTarget(target); err == nil && ft.isLink {
			links = append(links, target)
			linked[target] = ft
		}
	}
	var dumped map[string]chezmoi.DumpEntry
	if len(links) > 0 {
		var dumpErrs string
		var dumpStatus int
		dumped, dumpErrs, dumpStatus = chezmoi.Dump(links...)
		if dumpStatus != 0 {
			return errors.New(run.Failure("chezmoi dump", dumpErrs, dumpStatus))
		}
	}
	record := readRecord(env)
	for _, target := range checked {
		if differs[target] != "" || unknown[target] != "" || shared != "" {
			continue
		}
		if ft, isLink := linked[target]; isLink {
			rel, _ := filepath.Rel(env.Home, target)
			if entry, ok := dumped[rel]; ok && entry.Type == "file" {
				record.Set(target, syncrecord.Entry{Commit: strings.TrimSpace(head), Hash: ft.syncHash()})
				continue
			}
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

// readRecord returns the sync record, less each entry whose commit is not
// reachable from the checkout's HEAD, which reads as no entry: it is of
// another state repo, or of a history rewritten since. That the commit is in
// the checkout is not enough, as a rewritten history's commits stay until
// git collects them.
func readRecord(env *component.Env) *syncrecord.Record {
	record := syncrecord.Read(env.StateDir)
	synced := record.Paths()
	if len(synced) == 0 {
		return record
	}
	reachable := map[string]bool{}
	if out, status := run.Output("git", "-C", env.Repo, "rev-list", "HEAD"); status == 0 {
		for _, commit := range strings.Fields(out) {
			reachable[commit] = true
		}
	}
	for _, path := range synced {
		if entry, _ := record.Get(path); !reachable[entry.Commit] {
			record.Delete(path)
		}
	}
	return record
}
