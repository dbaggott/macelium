package apps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dbaggott/macelium/internal/chezmoistate"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// The apps protocol: besides after-apply, each of these scripts in an app's
// directory is optional, and runs with bash. check reports the app's own
// drift, read-only; adopt <key> writes the state repo for every Mac,
// adopt-local <key> this Mac's own files, and drop-local <key> removes this
// Mac's own version of a value the state repo declares, each of the last two
// appending the files it wrote or removed to the file MACELIUM_WRITTEN
// names. targets lists the dotfile targets the app adopts for: chezmoi's
// item for one becomes the app's.

// CheckTimeout is how long an app's check may run before it is that app's
// check error.
var CheckTimeout = 30 * time.Second

// appItem is what an app item's resolutions need: its app, the key its
// scripts take, and, for a target the app lists, the target's path.
type appItem struct {
	app, key, target string
}

// line is one item an app's check printed: <key>\t<summary>, then, when
// values is set, \t<current>\t<shared>\t<local>, an empty one being a value
// the app does not have.
type line struct {
	key, summary           string
	values                 bool
	current, shared, local string
}

// Target is a dotfile target an app lists in its targets file: the app,
// the line naming it and its path on this Mac.
type Target struct {
	App, Listed, Path string
}

// Targets returns the dotfile targets the apps that have an adopt list, by
// path. A line is a path, from the home directory when it starts ~/ or is
// relative; blank lines and those starting # are left out.
func Targets(env *component.Env) map[string]Target {
	out := map[string]Target{}
	if env.Apps == "" {
		return out
	}
	files, _ := filepath.Glob(filepath.Join(env.Apps, "*", "targets"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil || !paths.IsFile(f) {
			continue
		}
		app := filepath.Base(filepath.Dir(f))
		if _, ok := script(env.Apps, app, "adopt"); !ok {
			continue
		}
		for _, l := range strings.Split(string(data), "\n") {
			l = strings.TrimSpace(l)
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			path := l
			if rest, ok := strings.CutPrefix(l, "~/"); ok {
				path = filepath.Join(env.Home, rest)
			} else if !filepath.IsAbs(l) {
				path = filepath.Join(env.Home, l)
			}
			path = filepath.Clean(path)
			if _, taken := out[path]; !taken {
				out[path] = Target{App: app, Listed: l, Path: path}
			}
		}
	}
	return out
}

// IgnoredFiles returns the files this Mac ignores, by path: those recorded as
// files, and the targets recorded as an app's items.
func IgnoredFiles(env *component.Env) (map[string]bool, error) {
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	targets := Targets(env)
	for _, r := range recorded {
		for _, path := range filesOf(env, targets, r) {
			out[path] = true
		}
	}
	return out, nil
}

// filesOf returns the files a record ignores, by path, targets being the apps'.
func filesOf(env *component.Env, targets map[string]Target, r component.Ignored) []string {
	var files []string
	if rel, ok := ignored.DotfileOf(r); ok {
		files = append(files, filepath.Join(env.Home, rel))
	}
	for path, t := range targets {
		if ignored.AppItem(t.App, t.Listed).Key == r.Key {
			files = append(files, path)
		}
	}
	return files
}

// StopIgnoring stops ignoring the file at path on this Mac, however that is
// recorded, and reports whether it was ignored.
func StopIgnoring(rec *history.Record, env *component.Env, path string) (bool, error) {
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return false, err
	}
	targets := Targets(env)
	var keys []string
	for _, r := range recorded {
		if slices.Contains(filesOf(env, targets, r), path) {
			keys = append(keys, r.Key)
		}
	}
	if len(keys) == 0 {
		return false, nil
	}
	return true, ignored.Remove(rec, env.Home, keys)
}

// script returns the path of an app's script under the apps directory dir,
// and whether it is a file.
func script(dir, app, name string) (string, bool) {
	path := filepath.Join(dir, app, name)
	return path, paths.IsFile(path)
}

// appNames returns the apps, the directories under the apps directory.
func appNames(env *component.Env) []string {
	entries, _ := os.ReadDir(env.Apps)
	var names []string
	for _, e := range entries {
		if paths.IsDir(filepath.Join(env.Apps, e.Name())) {
			names = append(names, e.Name())
		}
	}
	return names
}

// runCheck runs an app's check from the checkout, with nothing on stdin and
// CheckTimeout to finish, and returns the items it printed, or why it
// failed.
func runCheck(env *component.Env, app string) ([]line, error) {
	path, ok := script(env.Apps, app, "check")
	if !ok {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), CheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", path)
	cmd.Dir = env.Repo
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Its own process group, so a timeout ends whatever it started too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	name := "apps/" + app + "/check"
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s ran past its %s timeout", name, CheckTimeout)
	}
	status := run.Status(err)
	printed := strings.TrimRight(stdout.String()+stderr.String(), "\n")
	switch status {
	case 0:
		return nil, nil
	case 2:
	default:
		return nil, errors.New(run.Failure(name, printed, status))
	}
	var lines []line
	seen := map[string]bool{}
	for _, text := range strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n") {
		fields := strings.Split(text, "\t")
		switch {
		case len(fields) == 2 && fields[0] != "":
			lines = append(lines, line{key: fields[0], summary: fields[1]})
		case len(fields) == 5 && fields[0] != "":
			lines = append(lines, line{key: fields[0], summary: fields[1], values: true, current: fields[2], shared: fields[3], local: fields[4]})
		default:
			return nil, fmt.Errorf("%s printed a line that is neither <key>\\t<summary> nor <key>\\t<summary>\\t<current>\\t<shared>\\t<local>: %q", name, text)
		}
	}
	for _, l := range lines {
		if seen[l.key] {
			return nil, fmt.Errorf("%s printed the key %q twice", name, l.key)
		}
		seen[l.key] = true
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("%s exited 2 but printed no item", name)
	}
	return lines, nil
}

// Status lines are two state columns and a path relative to the home
// directory.
var statusLine = regexp.MustCompile(`^[ ADMR]{2} `)

// targetStatus returns chezmoi status's line for each target that differs,
// by path. It reads the whole status, since chezmoi fails naming a target
// it does not manage.
func targetStatus(env *component.Env, targets map[string]Target) (map[string]string, error) {
	out := map[string]string{}
	if len(targets) == 0 {
		return out, nil
	}
	// Output, not Capture: chezmoi warns on stderr, of a stale config say.
	text, status := run.Output("chezmoi", "status")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi status", text, status))
	}
	for _, l := range strings.Split(text, "\n") {
		if !statusLine.MatchString(l) {
			continue
		}
		path := filepath.Join(env.Home, l[3:])
		if _, ok := targets[path]; ok {
			out[path] = l
		}
	}
	return out, nil
}

// checkApps runs every app's check at once, and returns their items and the
// chezmoi items for the targets they list, merged into the app's where its
// check names the target as targets does, with both sides' entries, and why
// any check failed. What this Mac ignores is among them.
func (c *Component) checkApps(env *component.Env) (mac, repo component.Inventory, shown []component.Shown, failed []string) {
	ignoring, err := ignored.Read(env.Home)
	if err != nil {
		return nil, nil, nil, []string{err.Error()}
	}
	add := func(app string, l *line, target *Target, status string, unwritten bool) {
		item, here, there := c.inspect(env, app, l, target, status, unwritten)
		record := ignored.AppItem(app, c.items[item.Key].key)
		if target != nil && slices.ContainsFunc(ignoring, func(r component.Ignored) bool { return r.Key == dotfileOf(env, target.Path).Key }) {
			record = dotfileOf(env, target.Path)
		}
		if record.Key != "" && slices.ContainsFunc(ignoring, func(r component.Ignored) bool { return r.Key == record.Key }) {
			here.Ignore, here.Exception = record, &component.Exception{As: component.AsIgnored}
			ignoring = slices.DeleteFunc(ignoring, func(r component.Ignored) bool { return r.Key == record.Key })
		}
		mac = append(mac, here)
		if there != nil {
			repo = append(repo, *there)
		}
		shown = append(shown, component.Shown{ID: item.Key, Item: item})
	}
	apps := appNames(env)
	lines := make([][]line, len(apps))
	errs := make([]error, len(apps))
	var wg sync.WaitGroup
	for i, app := range apps {
		wg.Go(func() { lines[i], errs[i] = runCheck(env, app) })
	}
	targets := Targets(env)
	statuses, terr := targetStatus(env, targets)
	var recorded map[string]chezmoistate.Entry
	if len(statuses) > 0 && terr == nil {
		recorded, terr = chezmoistate.Read()
	}
	unwritten := func(path string) bool { return chezmoistate.NeverWritten(recorded, statuses[path][:2], path) }
	wg.Wait()

	reported := map[string]bool{}
	for i, app := range apps {
		if errs[i] != nil {
			failed = append(failed, errs[i].Error())
			continue
		}
		for _, l := range lines[i] {
			var target *Target
			status := ""
			for path, t := range targets {
				if t.App == app && t.Listed == l.key {
					if s, ok := statuses[path]; ok {
						target, status = &t, s
					}
				}
			}
			if target != nil {
				reported[target.Path] = true
			}
			add(app, &l, target, status, target != nil && unwritten(target.Path))
		}
	}
	if terr != nil {
		failed = append(failed, terr.Error())
	}
	var unreported []string
	for path := range statuses {
		if !reported[path] {
			unreported = append(unreported, path)
		}
	}
	sort.Strings(unreported)
	for _, path := range unreported {
		t := targets[path]
		add(t.App, nil, &t, statuses[path], unwritten(path))
	}
	// Those ignored that no check reports now.
	for _, r := range ignoring {
		if ignored.IsAppItem(r) {
			mac = append(mac, component.Entry{ID: r.Key, Absent: true, Ignore: r, Exception: &component.Exception{As: component.AsIgnored}})
		}
	}
	return mac, repo, shown, failed
}

// dotfileOf is how the file at path is recorded as ignored, or zero for one
// outside the home directory.
func dotfileOf(env *component.Env, path string) component.Ignored {
	rel, _ := strings.CutPrefix(path, env.Home+"/")
	if filepath.IsAbs(rel) {
		return component.Ignored{}
	}
	return ignored.Dotfile(rel)
}

// inspect returns an app's item, the line its check printed, or chezmoi's
// status line for a target it lists, or both, and both sides' entries for it,
// the state repo's nil when it declares no value. What can be done is what
// the app has a script for. Its adopt writes the state repo, for
// a target only when it is a file edited on this Mac; adopt-local records
// this Mac's value, for a target only when the check reports it and this Mac
// has the file, or a value saved for it; after-apply,
// or for a target chezmoi apply, gives this Mac the declared one; and
// drop-local deletes its own value. What a check reports is ignored as the
// app's item, and any other target as a file.
//
// A target chezmoi never wrote (unwritten) is this Mac's own: it is asked
// about alone, adopted as one edited on this Mac is, and, when the state
// repo removes it, offers only its removal.
func (c *Component) inspect(env *component.Env, app string, l *line, target *Target, status string, unwritten bool) (it component.Item, mac component.Entry, repo *component.Entry) {
	dir := filepath.Join(env.Apps, app)
	has := func(name string) bool { _, ok := script(env.Apps, app, name); return ok }
	meta := appItem{app: app}
	it = component.Item{Component: name, Kind: component.Modified, Source: dir}
	if l != nil {
		meta.key = l.key
		it.Summary = app + ": " + l.summary
	}
	if target != nil {
		meta.key, meta.target = target.Listed, target.Path
		it.Target, it.Noun = target.Path, component.File
		if l == nil {
			it.Summary = app + ": " + status
		}
		if unwritten {
			it.Alone, it.Destructive = true, status[1] == 'D'
			if l == nil {
				it.Summary = app + ": " + path.Join("~", status[3:]) + " is already on this Mac, and differs from the state repo's"
				if it.Destructive {
					it.Summary = app + ": " + path.Join("~", status[3:]) + " is already on this Mac, and the state repo removes it"
				}
			}
		}
	}
	it.Key = "app:" + app + ":" + meta.key
	edited := strings.HasPrefix(status, "MM") || unwritten && strings.HasPrefix(status, " M")
	mac = component.Entry{
		ID: it.Key, Value: "this Mac's", Drifted: true, Stays: true, Edited: edited || unwritten,
		CanShare: has("adopt") && (target == nil || edited), CanKeep: has("adopt-local") && l != nil,
	}
	repo = &component.Entry{ID: it.Key, Value: "the state repo's", Deletes: status != "" && status[1] == 'D'}
	if target == nil && !has("after-apply") {
		mac.CannotFollow = app + " has no after-apply hook"
	}
	switch {
	case l != nil:
		mac.Ignore = ignored.AppItem(app, meta.key)
	case !paths.IsDir(target.Path):
		mac.Ignore = dotfileOf(env, target.Path)
	}
	repo.Ignore = mac.Ignore
	if l != nil && l.values {
		it.Current = valueOr(l.current, component.NotSet)
		it.Declared = valueOr(l.shared, component.NotDeclared)
		mac.Value, repo.Value = it.Current, it.Declared
		if l.shared == "" && (target == nil || l.local != "") {
			repo = nil
		}
		if l.local != "" {
			// The declared value is this Mac's own.
			it.Declared, it.Source, it.Local = l.local, "", true
			it.InsteadOf = &component.SharedValue{Shared: l.shared}
			mac.Exception = &component.Exception{As: component.AsLocal, Value: l.local, Stuck: !has("drop-local")}
			if l.shared != "" {
				it.InsteadOf.Source = dir
			}
		}
	}
	// With a value saved for this Mac only, the item is that value, not the file.
	mac.Absent = target != nil && status[1] == 'A' && mac.Exception == nil
	if c.items == nil {
		c.items = map[string]appItem{}
	}
	c.items[it.Key] = meta
	return it, mac, repo
}

func valueOr(v, none string) string {
	if v == "" {
		return none
	}
	return v
}

// runScript runs an app's script with key as its argument from dir, on the
// terminal, with env added to its environment, and fails naming it when it
// exits non-zero.
func runScript(x component.Executor, path, dir, key string, env ...string) error {
	cmd := exec.Command("bash", path, key)
	cmd.Dir = dir
	// Only adopt-local and drop-local get a MACELIUM_WRITTEN, the one
	// runLocal adds: not one from the environment macelium was run in.
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "MACELIUM_WRITTEN=")
	}), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, x.Out(), x.Err()
	if status := run.Status(cmd.Run()); status != 0 {
		return fmt.Errorf("`%s %s` exited %d", path, key, status)
	}
	return nil
}

// Touches returns the whole checkout: an app's adopt can write any path,
// and one already changed before it ran would be left out of the commit.
func (c *Component) Touches(*component.Env, []component.Decision) []string { return []string{"."} }

// Adopt runs each item's app's adopt <key> from w's root, with
// MACELIUM_REPO naming the root. One that fails stops the adoption, since
// what it wrote before failing would otherwise be committed.
func (c *Component) Adopt(x component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	rel, err := filepath.Rel(env.Repo, env.Apps)
	if err != nil {
		return nil, err
	}
	for _, item := range decisions {
		meta := c.items[item.Key]
		fmt.Fprintf(x.Out(), "%s: adopt %s\n", meta.app, meta.key)
		err := w.Run(func(root string) error {
			path, _ := script(filepath.Join(root, rel), meta.app, "adopt")
			return runScript(x, path, root, meta.key, "MACELIUM_REPO="+root)
		})
		if err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// Record runs adopt-local <key>, from the checkout, for each value to keep on
// this Mac only, and drop-local <key> for each saved value that the state
// repo's replaces, and records what is ignored. It returns the files the
// scripts listed as written. A script that fails is an error naming it, since
// its value was not saved.
func (c *Component) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	var written []string
	if wrote, err := ignored.Settle(x.History(), env.Home, decisions); err != nil {
		return nil, nil, err
	} else if wrote {
		written = append(written, ignored.File(env.Home))
	}
	var keep, drop []component.Decision
	for _, d := range decisions {
		if d.Outcome.Mac == component.MacLocal {
			keep = append(keep, d)
		} else if d.Outcome.Mac == component.MacFollow && d.Compared.Treatment() == component.AsLocal {
			drop = append(drop, d)
		}
	}
	kept, err := c.runEach(x, env, keep, "adopt-local")
	written = append(written, kept...)
	if err != nil {
		return written, nil, err
	}
	dropped, err := c.runEach(x, env, drop, "drop-local")
	return append(written, dropped...), nil, err
}

// runEach runs each decision's app's script name with its key, from the
// checkout, and returns the files they listed as written, a failing
// script's included, since what it wrote stays. It stops at one that fails.
func (c *Component) runEach(x component.Executor, env *component.Env, decisions []component.Decision, name string) ([]string, error) {
	var written []string
	for _, item := range decisions {
		meta := c.items[item.Key]
		fmt.Fprintf(x.Out(), "%s: %s %s\n", meta.app, name, meta.key)
		path, _ := script(env.Apps, meta.app, name)
		w, err := runLocal(x, path, env.Repo, meta.key, env.Home)
		for _, p := range w {
			if !slices.Contains(written, p) {
				written = append(written, p)
			}
		}
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// runLocal runs an app's adopt-local or drop-local as runScript does, with
// MACELIUM_WRITTEN naming a file for it to append the files it wrote to,
// and returns those files: each line that is an absolute path or starts
// ~/, from home. It returns them when the script fails too, since what it
// wrote stays.
func runLocal(x component.Executor, path, dir, key, home string) ([]string, error) {
	f, err := os.CreateTemp("", "macelium-written-")
	if err != nil {
		return nil, err
	}
	listed := f.Name()
	defer func() { _ = os.Remove(listed) }()
	if err := f.Close(); err != nil {
		return nil, err
	}
	err = runScript(x, path, dir, key, "MACELIUM_WRITTEN="+listed)
	// A script that removed the file listed nothing.
	data, rerr := os.ReadFile(listed)
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return nil, errors.Join(err, rerr)
	}
	var written []string
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimRight(l, " \t\r")
		if l == "" {
			continue
		}
		if p, ok := writtenPath(l, home); ok {
			written = append(written, p)
		} else {
			fmt.Fprintf(x.Err(), "%s listed %q in MACELIUM_WRITTEN, which is neither an absolute path nor one starting ~/\n", path, l)
		}
	}
	return written, err
}

// writtenPath returns the file a line of MACELIUM_WRITTEN names, from home
// when it starts ~/, and whether it names one: an absolute path or one
// starting ~/ with more after it.
func writtenPath(text, home string) (string, bool) {
	if rest, ok := strings.CutPrefix(text, "~/"); ok {
		return filepath.Join(home, rest), rest != ""
	}
	if filepath.IsAbs(text) {
		return filepath.Clean(text), true
	}
	return "", false
}
