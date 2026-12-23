package dotfiles

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/run"
)

// A startup file is a dotfile a shell runs as it starts, and whose .local file
// macelium puts lines of its own in (internal/component/driftcheck).

// loadersAreAbsent is whether a file on this machine holding only what loads
// its .local file counts as not there, since macelium creates such files.
var loadersAreAbsent bool

// SetLoadersAreAbsent sets whether a file holding only what loads its .local
// file counts as not there.
func SetLoadersAreAbsent(absent bool) { loadersAreAbsent = absent }

// onlyLoads reports whether the file rel, from the home directory, holds only
// what loads its .local file, and so counts as not there.
func onlyLoads(home, rel string) bool {
	local := localOf(rel)
	if !loadersAreAbsent || local.path == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(home, rel))
	return err == nil && strings.TrimSpace(string(data)) == local.loads()
}

// Startup is a startup file, as it is on this machine and in the state repo.
type Startup struct {
	// Rel is its path from the home directory, and Local its .local file's.
	Rel, Local string
	// Here is whether this machine has it, one holding only what loads its
	// .local file included, and Loads whether it then loads that.
	Here, Loads bool
	// Shared is whether the state repo says what it holds.
	Shared bool
	// Source is the state repo's source of it when that can be given the line
	// that loads its .local file, and lacks it, and this machine has no other
	// version of the file to settle first. Otherwise it is "".
	Source string
}

// ReadStartup reads the startup file rel, a path from the home directory with a
// .local file. It asks chezmoi about it only when it doesn't load that.
func ReadStartup(env *component.Env, rel string) (Startup, error) {
	s := Startup{Rel: rel, Local: localOf(rel).path}
	target := filepath.Join(env.Home, rel)
	data, err := os.ReadFile(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	s.Here = err == nil
	s.Loads = s.Here && loadsLocal(string(data), s.Local)
	if s.Loads && !onlyLoads(env.Home, rel) {
		return s, nil
	}
	source, status := chezmoi.SourcePath(target)
	if status != 0 {
		return s, notManaged(target)
	}
	rules, err := readOSRules(env)
	if err != nil {
		return s, err
	}
	if rules.forOtherOS(rel) {
		return s, nil
	}
	// What chezmoi only creates is this machine's once it is there.
	if strings.HasPrefix(filepath.Base(source), "create_") {
		return s, nil
	}
	ignores, err := ignoring(env)
	if err != nil {
		return s, err
	}
	if ignores(target) {
		return s, nil
	}
	s.Shared = true
	shared, _, status := chezmoi.Cat(target)
	differs := s.Here && !onlyLoads(env.Home, rel) && !bytes.Equal(shared, data)
	if status == 0 && !differs && !loadsLocal(string(shared), s.Local) && inCheckout(env, source) && sourceKind(source) != otherSource {
		s.Source = source
	}
	return s, nil
}

// notManaged returns nil when chezmoi doesn't manage target, for which it named
// no source, and why that can't be told otherwise.
func notManaged(target string) error {
	managed, errs, status := chezmoi.Managed("--path-style=absolute")
	if status != 0 {
		return errors.New(run.Failure("chezmoi managed", errs, status))
	}
	if slices.Contains(strings.Split(managed, "\n"), target) {
		return errors.New("chezmoi named no source for " + target)
	}
	return nil
}

// sources is a shell's command that runs a file, where a command can start.
var sources = regexp.MustCompile(`(^|[\s;&|({])(\.|source)\s`)

// loadsLocal reports whether a line of content that is no comment runs a file
// and names the .local file local.
func loadsLocal(content, local string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, local) && sources.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			return true
		}
	}
	return false
}

// LoadLocal adds the line that loads its .local file to the end of the startup
// file s, which this machine alone has a say in, after rec saves a copy, or
// creates it with that line alone.
func LoadLocal(rec *history.Record, env *component.Env, s Startup) error {
	// What a symlink leads to is edited, and the link stays.
	target, err := rec.LandsOn(filepath.Join(env.Home, s.Rel))
	if err != nil {
		return err
	}
	if !s.Here {
		return createFile(rec, target, localOf(s.Rel).loads()+"\n")
	}
	return appendLines(rec, target, []string{localOf(s.Rel).loads()}, false)
}

// createFile writes a file that is not there, with the mode chezmoi gives one.
func createFile(rec *history.Record, path, text string) error {
	if err := rec.Save(history.Change{Path: path, Effect: history.Create, By: name, Why: history.Followed}).Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

// AddToLocal adds line to the end of the .local file of the startup file s,
// after rec saves a copy, unless it has it.
func AddToLocal(rec *history.Record, env *component.Env, s Startup, line string) error {
	return appendLines(rec, filepath.Join(env.Home, s.Local), []string{line}, false)
}

// ShareLoader adds what loads its .local file to the end of the state repo's
// source of the startup file s, under w's root. It returns the source, relative
// to the checkout, and why it was not changed, when it is no plain file.
func ShareLoader(w component.StateWriter, env *component.Env, s Startup) (source, why string, err error) {
	source, err = filepath.Rel(env.Repo, s.Source)
	if err != nil {
		return "", "", err
	}
	if sourceKind(s.Source) != plainFile {
		return source, filepath.Base(source) + " is a template or a modify_ script", nil
	}
	return source, "", w.Edit(func(root string) ([]string, error) {
		file := filepath.Join(root, source)
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		return []string{source}, os.WriteFile(file, []byte(localOf(s.Rel).loadedBy(string(data))+"\n"), 0o644)
	})
}
