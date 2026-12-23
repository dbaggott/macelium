package dotfiles

import (
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/declare"
	"github.com/dbaggott/macelium/internal/paths"
)

// OSContract is the first state repo contract in which a target can be for one
// OS because the user marked it (Mark) or by its name (companionOS). Before it,
// a mark's line is an error, and such a name means nothing.
const OSContract = 4

// Mark is the user's word on which OS a target, a file or a script, is for: OS,
// or "" for any, which the built-in catalog says otherwise of. Path is from the
// home directory, as chezmoi managed lists it, and is no pattern.
type Mark struct {
	Path string
	OS   OS
}

// markWords are the words that start a mark's line, by its OS.
var markWords = map[OS]string{MacOS: "macos", Linux: "linux", "": "both"}

// ParseOS returns the OS a word of a mark's line, or of the command that writes
// one, names, or "" for both.
func ParseOS(word string) (o OS, ok bool) {
	for o, w := range markWords {
		if w == word {
			return o, true
		}
	}
	return "", false
}

// Only is how o is named as what a file is for.
func (o OS) Only() string {
	if o == "" {
		return "macOS and Linux"
	}
	return string(o) + " only"
}

// Marks are the user's marks, one a path.
type Marks []Mark

func (m Marks) index(rel string) int {
	rel = paths.FoldCase(rel)
	return slices.IndexFunc(m, func(mark Mark) bool { return paths.FoldCase(mark.Path) == rel })
}

// With returns the marks with rel for o alone, or for any OS when o is "". A
// mark that only says what holds without one is left out.
func (m Marks) With(rel string, o OS) Marks {
	m = slices.Clone(m)
	i := m.index(rel)
	switch {
	case o == builtInOS(rel) && i >= 0:
		return slices.Delete(m, i, i+1)
	case o == builtInOS(rel):
		return m
	case i >= 0:
		m[i].OS = o
		return m
	}
	return append(m, Mark{Path: rel, OS: o})
}

// companionSuffixes end the names of the companions for one OS: shared files
// that a file with a .local file loads before it.
var companionSuffixes = map[OS]string{MacOS: ".macos", Linux: ".linux"}

// companionFor returns the companion for o of the file rel, with no path when
// rel has no companions.
func companionFor(rel string, o OS) dotLocal {
	local := localOf(rel)
	if local.path != "" {
		local.path = rel + companionSuffixes[o]
	}
	return local
}

// companionOS returns the OS whose companion rel is, or "" for no companion.
func companionOS(rel string) OS {
	for o, suffix := range companionSuffixes {
		if base, ok := strings.CutSuffix(rel, suffix); ok && localOf(base).path != "" {
			return o
		}
	}
	return ""
}

// osRules say which OS each target is for.
type osRules struct {
	marks Marks
	// companions is whether a companion's name says which OS it is for.
	companions bool
}

// readOSRules returns the rules of env's state repo.
func readOSRules(env *component.Env) (osRules, error) {
	if env.Repo == "" {
		return osRules{}, nil
	}
	list, err := ReadList(env.Repo)
	return osRules{marks: list.Marks, companions: repoContract(env.Repo) >= OSContract}, err
}

// osOf returns the one OS that rel, a target from the home directory, is for,
// or "" for a target that is for any. No mark changes what ~/Library or a
// companion's name says.
func (r osRules) osOf(rel string) OS {
	if o := fixedOS(rel, r.companions); o != "" {
		return o
	}
	if i := r.marks.index(rel); i >= 0 {
		return r.marks[i].OS
	}
	return builtInOS(rel)
}

// forOtherOS reports whether rel, a target from the home directory, is for
// another OS. Such a target is never given to chezmoi, so it is neither
// rendered, compared, written nor run, and nothing is said of it.
func (r osRules) forOtherOS(rel string) bool {
	o := r.osOf(rel)
	return o != "" && o != thisOS
}

// fixedOS returns the OS that where rel is, or its name, says it is for,
// companions being whether a companion's name does.
func fixedOS(rel string, companions bool) OS {
	if within([]string{"Library"}, rel) {
		return MacOS
	}
	if companions {
		return companionOS(rel)
	}
	return ""
}

// builtInOS returns the OS the built-in catalog says rel is for, or "".
func builtInOS(rel string) OS {
	for _, a := range lookedFor {
		for _, f := range a.files {
			if f.path == rel {
				return f.os
			}
		}
	}
	return ""
}

// CannotMark returns why the user can't say which OS rel is for, or "".
func CannotMark(rel string) string {
	shown := path.Join("~", rel)
	switch o := fixedOS(rel, true); {
	case o == "":
		return ""
	case o == companionOS(rel):
		return shown + " is for " + o.Only() + ", as its name says."
	}
	return shown + " is for macOS only, as everything in ~/Library is."
}

// UsedWithLinux reports whether env's state repo is used with Linux: this
// machine runs it, or the state repo has something tied to an OS, a mark or a
// companion. Without that, a Mac is offered nothing about Linux.
func UsedWithLinux(env *component.Env) (bool, error) {
	if thisOS == Linux {
		return true, nil
	}
	rules, err := readOSRules(env)
	if err != nil || !rules.companions {
		return false, err
	}
	if len(rules.marks) > 0 {
		return true, nil
	}
	here, off, err := managedHere(env, "--include=files,symlinks")
	return slices.ContainsFunc(append(here, off...), func(rel string) bool { return companionOS(rel) != "" }), err
}

// Target returns the target the state repo has at rel, whose letter case can
// differ from it, or rel for none, and whether it is a folder there.
func Target(env *component.Env, rel string) (named string, folder bool, err error) {
	has := func(filter string) bool {
		here, off, herr := managedHere(env, filter)
		if err == nil {
			err = herr
		}
		listed := append(here, off...)
		i := slices.IndexFunc(listed, func(t string) bool { return paths.FoldCase(t) == paths.FoldCase(rel) })
		if i >= 0 {
			rel = listed[i]
		}
		return i >= 0
	}
	folder = has("--include=dirs")
	if !folder {
		has("--exclude=dirs")
	}
	return rel, folder, err
}

// repoContract returns the contract the state repo at repo is written to, or 0
// when it can't be told.
func repoContract(repo string) int {
	conf, err := os.ReadFile(filepath.Join(repo, manifestFile))
	if err != nil {
		return 0
	}
	declared, _ := declare.Contract(conf)
	n, _ := strconv.Atoi(declared)
	return n
}

// manifestFile is the state repo's manifest, which declares its contract.
const manifestFile = "macelium.conf"

// ListFiles returns the files of the state repo at repo, by path, that give it
// list, and a contract of at least contract and what list needs: those of
// ListFile and the manifest that change.
func ListFiles(repo string, list SharedList, contract int) (map[string][]byte, error) {
	files := map[string][]byte{}
	was, err := ReadList(repo)
	if err != nil {
		return nil, err
	}
	contract = max(contract, list.contract())
	now := repoContract(repo)
	// Before PatternContract, a path's special characters are not escaped.
	rewrite := now < PatternContract && contract >= PatternContract && len(list.Lines) > 0
	if rewrite || !reflect.DeepEqual(was, list) {
		files[ListFile] = []byte(list.String())
	}
	if now < contract {
		conf, err := os.ReadFile(filepath.Join(repo, manifestFile))
		if err != nil {
			return nil, err
		}
		files[manifestFile] = declare.RaiseContract(conf, contract)
	}
	return files, nil
}

// NowForOneOS returns, a line each, the files the state repo has that raising
// its contract to OSContract makes for one OS, by their names, or none when it
// has that contract.
func NowForOneOS(env *component.Env) ([]string, error) {
	if repoContract(env.Repo) >= OSContract {
		return nil, nil
	}
	here, off, err := managedHere(env, "--include=files,symlinks")
	var lines []string
	for _, rel := range append(here, off...) {
		if o := companionOS(rel); o != "" {
			lines = append(lines, path.Join("~", rel)+" is now for "+o.Only()+", as its name says.")
		}
	}
	return lines, err
}

// raises reports whether d writes the first thing that needs OSContract, in a
// state repo written to an older one.
func raises(env *component.Env, d component.Decision) bool {
	return repoContract(env.Repo) < OSContract && needsOSContract(d)
}

// needsOSContract reports whether d writes a mark or a companion for one OS.
func needsOSContract(d component.Decision) bool {
	return marks(d) || d.Outcome.Repo == component.RepoTied && d.Tie.MovedTo != "" || adds(d) && companionOS(homePath(d.Item)) != ""
}

// marks reports whether d writes a mark: for this OS, of a file it adds, or
// for the other one.
func marks(d component.Decision) bool {
	return d.Outcome.Repo == component.RepoMarked || d.OneOS
}

// writeMarks writes the marks of decisions under w's root, and the contract
// that they, and any companion decisions write, need.
func (c *Component) writeMarks(w component.StateWriter, env *component.Env, decisions []component.Decision) error {
	contract := 0
	if slices.ContainsFunc(decisions, needsOSContract) {
		contract = OSContract
	}
	list, err := ReadList(env.Repo)
	if err != nil {
		return err
	}
	for _, d := range decisions {
		if marks(d) {
			list.Marks = list.Marks.With(homePath(d.Item), OS(d.OnlyFor))
		}
	}
	files, err := ListFiles(env.Repo, list, contract)
	if err != nil || len(files) == 0 {
		return err
	}
	return w.Edit(func(root string) ([]string, error) {
		var written []string
		for rel, data := range files {
			written = append(written, rel)
			if err := os.WriteFile(filepath.Join(root, rel), data, 0o644); err != nil {
				return written, err
			}
		}
		return written, nil
	})
}
