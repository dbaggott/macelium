package dotfiles

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoistate"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// lookedFor are the files, from the home directory, offered for the state repo
// when it lacks them.
var lookedFor = []string{".zshrc", ".gitconfig", ".config/mise/config.toml"}

// The line a ~/.zshrc added to the state repo ends with, and the section a
// ~/.gitconfig does, so that each Mac's own differences load last.
const (
	zshrcLocalLine        = "[[ -r ~/.zshrc.local ]] && source ~/.zshrc.local"
	gitconfigLocalSection = "[include]\n\tpath = ~/.gitconfig.local"
)

var (
	userHeader = regexp.MustCompile(`^[[:space:]]*\[user\][[:space:]]*$`)
	nameKey    = regexp.MustCompile(`^[[:space:]]*name[[:space:]]*=`)
	emailKey   = regexp.MustCompile(`^[[:space:]]*email[[:space:]]*=`)
)

// GitconfigTemplate returns a gitconfig as a chezmoi template: its [user]
// name and email read the state repo's values, any {{ in it stays literal,
// and it loads ~/.gitconfig.local last.
func GitconfigTemplate(content string) string {
	return gitconfigWith(content, "{{ .git_name }}", "{{ .git_email }}", `{{ "{{" }}`)
}

// gitconfigWith returns a gitconfig with its [user] name and email, and any {{,
// replaced, and loading ~/.gitconfig.local last.
func gitconfigWith(content, name, email, braces string) string {
	var out []string
	user := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.ReplaceAll(line, "{{", braces)
		lower := strings.ToLower(line)
		switch {
		case sectionHeader.MatchString(line):
			user = userHeader.MatchString(lower)
			out = append(out, line)
		case user && nameKey.MatchString(lower):
			out = append(out, line[:len(nameKey.FindString(lower))]+" "+name)
		case user && emailKey.MatchString(lower):
			out = append(out, line[:len(emailKey.FindString(lower))]+" "+email)
		default:
			out = append(out, line)
		}
	}
	return loadingLocal(".gitconfig", strings.Join(out, "\n"))
}

// LoadingZshrcLocal returns a zshrc that loads ~/.zshrc.local last.
func LoadingZshrcLocal(content string) string { return loadingLocal(".zshrc", content) }

// loadingLocal returns the content of the file rel with what loads its .local
// file at its end, when it has one and does not already.
func loadingLocal(rel, content string) string {
	content = strings.TrimRight(content, "\n")
	last := func(n int) string {
		var nonBlank []string
		for _, l := range strings.Split(content, "\n") {
			if strings.TrimSpace(l) != "" {
				nonBlank = append(nonBlank, l)
			}
		}
		return strings.Join(nonBlank[max(0, len(nonBlank)-n):], "\n")
	}
	switch {
	case rel == ".zshrc" && last(1) != zshrcLocalLine:
		return content + "\n" + zshrcLocalLine
	case rel == ".gitconfig" && last(2) != gitconfigLocalSection:
		return content + "\n\n" + gitconfigLocalSection
	}
	return content
}

// SourceName returns the path in chezmoi's source, under that of dir, of the
// file rel under dir, marking private the file, and each directory it is in
// there, that only its owner can read here, as chezmoi add does.
func SourceName(dir, rel string) string {
	var names []string
	for _, name := range strings.Split(rel, "/") {
		dir = filepath.Join(dir, name)
		if rest, dotted := strings.CutPrefix(name, "."); dotted {
			name = "dot_" + rest
		}
		if info, err := os.Stat(dir); err == nil && ownerOnly(info) {
			name = "private_" + name
		}
		names = append(names, name)
	}
	return filepath.Join(names...)
}

// ownerOnly reports whether a file or directory gives no one but its owner
// any access.
func ownerOnly(info os.FileInfo) bool { return info.Mode().Perm()&0o077 == 0 }

// TargetsOf returns the path of a file under the home directory and those of
// the directories it is in there, each a target of chezmoi's, or why chezmoi
// must not write them: one is a symlink, which chezmoi would replace, or has a
// mode chezmoi would open to more users.
func TargetsOf(home, rel string) (targets []string, why string) {
	return targetsFrom(home, "", rel)
}

// targetsFrom is TargetsOf, where the state repo already has the directory
// managed, from the home directory, or "": it and those above it keep their
// modes.
func targetsFrom(home, managed, rel string) (targets []string, why string) {
	for ; rel != "."; rel = filepath.Dir(rel) {
		file := filepath.Join(home, rel)
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err.Error()
		}
		shown := path.Join("~", rel)
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, shown + " is a symlink, which chezmoi would replace with a copy."
		}
		if managed != "" && (rel == managed || strings.HasPrefix(managed, rel+"/")) {
			continue
		}
		// What chezmoi gives a target not marked private (SourceName).
		private, mode := os.FileMode(0o600), os.FileMode(0o644)
		if info.IsDir() {
			private, mode = 0o700, 0o755
		}
		if !ownerOnly(info) && mode&0o077&^info.Mode().Perm() != 0 {
			return nil, fmt.Sprintf("Other users would get more access to %s than its mode, %o, gives them. Make it %o or %o first.",
				shown, info.Mode().Perm(), private, mode)
		}
		targets = append(targets, file)
	}
	return targets, ""
}

// ReadTrimmed returns a file's content without its trailing newlines.
func ReadTrimmed(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimRight(string(data), "\n")
}

// hasLines reports whether text has lines, together, anywhere in it.
func hasLines(text, lines string) bool {
	return strings.Contains("\n"+text+"\n", "\n"+lines+"\n")
}

// withLines returns a .local file's text with lines, which it may have.
func withLines(text, lines string) string {
	if lines == "" || hasLines(text, lines) {
		return text
	}
	return joinText(text, lines)
}

// SaveLocal adds lines, which can hold secrets, to a .local file that does not
// have them, then last at its end, leaving it mode 0600, and returns what puts
// it back.
func SaveLocal(path, lines, last string) (undo func() error, err error) {
	undo = func() error { return nil }
	if lines == "" && last == "" {
		return undo, nil
	}
	text, err := component.ReadText(path)
	if err != nil {
		return nil, err
	}
	if hasLines(text, lines) {
		lines = ""
	}
	if add := joinText(lines, last); add != "" {
		if undo, err = appendLines(path, strings.Split(add, "\n")); err != nil {
			return nil, err
		}
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(err, undo())
	}
	return undo, nil
}

// NewFile is a file on this Mac that the state repo lacks, as the last full
// Check read it.
type NewFile struct {
	// Content is the file's, without its trailing newlines.
	Content string
	// LoadsLocal is whether adding it makes it load its .local file, and
	// KeepsIdentity whether that file gets this Mac's git name or email.
	LoadsLocal, KeepsIdentity bool
	// Unscanned is whether gitleaks could not scan it.
	Unscanned bool

	live    []byte
	secrets []int
	// The targets to write once it is added.
	targets []string
	moved   addedFile
	whole   addedFile
}

// addedFile is a new file as it goes into the state repo, and what its .local
// file gets: the lines moved, and what keeps the git identity.
type addedFile struct{ source, local, identity string }

// NewFile returns the file of a new item, when the last Check was full.
func (c *Component) NewFile(target string) (NewFile, bool) {
	f, ok := c.newFiles[target]
	return f, ok
}

// isNew reports whether an item is a file the state repo lacks.
func isNew(item component.Item) bool { return item.Kind == component.Unlisted }

// findNew returns the files looked for that this Mac has and chezmoi neither
// manages nor is told to ignore, as differs, the IDs chezmoi status lists, and
// chezmoi itself say.
func findNew(env *component.Env, differs map[string]bool) ([]string, error) {
	var found []string
	if env.Repo == "" {
		return nil, nil
	}
	for _, rel := range lookedFor {
		file := filepath.Join(env.Home, rel)
		if !paths.IsFile(file) || differs[targetID(rel)] {
			continue
		}
		if _, status := run.Output("chezmoi", "source-path", file); status != 0 {
			found = append(found, rel)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	out, errs, status := run.Split("chezmoi", "ignored")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi ignored", errs, status))
	}
	// An ignored directory is listed without what it holds.
	skip := strings.Split(out, "\n")
	return slices.DeleteFunc(found, func(rel string) bool {
		return slices.ContainsFunc(skip, func(s string) bool { return s != "" && strings.HasPrefix(rel+"/", s+"/") })
	}), nil
}

// inspectNew returns the item of a file the state repo lacks, and this Mac's
// entry for it. With full, it reads what adding it would do.
func (c *Component) inspectNew(env *component.Env, rel string, full bool) (component.Item, component.Entry, error) {
	target := filepath.Join(env.Home, rel)
	source, targets, why := newSource(env, rel)
	it := component.Item{
		Component: name, Kind: component.Unlisted, Key: targetID(rel), Noun: component.File,
		Current: "on this Mac", Declared: component.NotDeclared, Source: source, Target: target,
		Summary: path.Join("~", rel) + " (not in the state repo)", Alone: true, LocalFile: localFile(rel),
	}
	mac := component.Entry{ID: it.Key, Value: it.Current, Stays: true, CanShare: why == "", Ignore: ignored.Dotfile(rel)}
	if why != "" {
		it.Description = "macelium can't add this file. " + why
	}
	if !full {
		return it, mac, nil
	}
	f, movable, changesIdentity, err := readNew(env, rel)
	if err != nil {
		return it, mac, err
	}
	if changesIdentity && why == "" {
		mac.CanShare = false
		it.Description = "macelium can't add this file. Adding it would change your git name or email on this Mac."
	}
	f.targets = targets
	it.Secrets, it.SecretsMove = shortened(f.Content, f.secrets), movable
	c.newFiles[target] = f
	return it, mac, nil
}

// newSource returns where the source of a file the state repo lacks goes, in
// the source of the closest directory it is in that the state repo has, and
// the targets to write for it, or why it can't be added.
func newSource(env *component.Env, rel string) (source string, targets []string, why string) {
	in, managed := sourceDir(env.Repo), ""
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		if out, status := run.Output("chezmoi", "source-path", filepath.Join(env.Home, dir)); status == 0 {
			in, managed = out, dir
			break
		}
	}
	below, err := filepath.Rel(filepath.Join(env.Home, managed), filepath.Join(env.Home, rel))
	if err != nil {
		return "", nil, err.Error()
	}
	source = filepath.Join(in, SourceName(filepath.Join(env.Home, managed), below))
	targets, why = targetsFrom(env.Home, managed, rel)
	if rel == ".gitconfig" && identityData(env.Repo) {
		source += ".tmpl"
	}
	return source, targets, why
}

// identityData reports whether the state repo's chezmoi data has the git name
// and email a gitconfig template reads.
func identityData(repo string) bool {
	data := staterepo.ChezmoiData(repo)
	return staterepo.ChezmoiString(data, "git_name") != "" && staterepo.ChezmoiString(data, "git_email") != ""
}

// readNew reads a file the state repo lacks, and works out how it goes into
// the state repo and what its .local file gets, with the lines that look like
// secrets moved there, when movable says they can be, and with them included.
// changesIdentity is whether this Mac's git name or email would change all the
// same.
func readNew(env *component.Env, rel string) (f NewFile, movable, changesIdentity bool, err error) {
	if f.live, err = os.ReadFile(filepath.Join(env.Home, rel)); err != nil {
		return f, false, false, err
	}
	gitconfig := rel == ".gitconfig"
	f.Content = strings.TrimRight(string(f.live), "\n")
	move, fixed, scanErr := FindSecrets(gitconfig, f.Content)
	f.Unscanned = scanErr != nil
	f.secrets = append(move, fixed...)
	slices.Sort(f.secrets)
	movable = len(fixed) == 0 && companions[rel] != ""
	f.LoadsLocal = loadingLocal(rel, f.Content) != f.Content

	for _, v := range []struct {
		to      *addedFile
		content string
		local   string
	}{
		{&f.whole, f.Content, ""},
		{&f.moved, SplitLines(true, f.secrets, gitconfig, f.Content), SplitLines(false, f.secrets, gitconfig, f.Content)},
	} {
		*v.to = addedFile{source: loadingLocal(rel, v.content), local: v.local}
		if !gitconfig {
			continue
		}
		written := v.to.source
		if identityData(env.Repo) {
			v.to.source = GitconfigTemplate(v.content)
			// This Mac's own chezmoi config can change the data.
			data, _ := run.Output("chezmoi", "data", "--format", "json")
			written = gitconfigWith(v.content, staterepo.ChezmoiString(data, "git_name"), staterepo.ChezmoiString(data, "git_email"), "{{")
		}
		text, err := component.ReadText(filepath.Join(env.Home, companions[rel]))
		if err != nil {
			return f, false, false, err
		}
		var kept bool
		if v.to.identity, kept, err = keepIdentity(env.Home, written, withLines(text, v.local)); err != nil {
			return f, false, false, err
		}
		changesIdentity = changesIdentity || !kept
		f.KeepsIdentity = v.to.identity != ""
	}
	return f, movable, changesIdentity, nil
}

// localFile returns a file's .local file as the operator sees it, or "".
func localFile(rel string) string {
	if companion, ok := companions[rel]; ok {
		return path.Join("~", companion)
	}
	return ""
}

// added returns a new item's file as d has it added.
func (f NewFile) added(d component.Decision) addedFile {
	if d.WithSecrets {
		return f.whole
	}
	return f.moved
}

// addNew writes a new item's file, as it was shown, into the state repo under
// w's root, having w accept the lines that look like secrets when d includes
// them.
func (c *Component) addNew(w component.StateWriter, env *component.Env, d component.Decision) ([]component.Refusal, error) {
	f, ok := c.newFiles[d.Target]
	switch {
	case !ok:
		return nil, errors.New(d.Target + " was not read")
	case len(d.Secrets) > 0 && !d.SecretsMove && !d.WithSecrets:
		return []component.Refusal{{Item: d.Item, Why: "the lines that look like secrets can't be moved safely"}}, nil
	case paths.Exists(d.Source):
		return []component.Refusal{{Item: d.Item, Why: d.Source + " already exists"}}, nil
	}
	rel, err := sourcePath(env, d.Item)
	if err != nil {
		return nil, err
	}
	// chezmoi's record of a file the state repo once had would have the next
	// run take this Mac's for one chezmoi wrote (KeepLines). It stays deleted
	// when the commit is kept, though not pushed.
	if _, ok := c.recorded[d.Target]; ok {
		restore, err := chezmoistate.Snapshot([]string{d.Target})
		if err != nil {
			return nil, err
		}
		w.OnDiscard(func() error {
			if paths.Exists(d.Source) {
				return nil
			}
			return restore()
		})
		if err := chezmoistate.Forget(d.Target); err != nil {
			return nil, err
		}
	}
	source := f.added(d).source + "\n"
	err = w.Edit(func(root string) ([]string, error) {
		file := filepath.Join(root, rel)
		// A directory left behind would be one chezmoi manages.
		var made []string
		for dir := filepath.Dir(file); !paths.Exists(dir); dir = filepath.Dir(dir) {
			made = append(made, dir)
		}
		w.OnDiscard(func() error {
			for _, dir := range made {
				// One that still holds something stays.
				_ = os.Remove(dir)
			}
			return nil
		})
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return nil, err
		}
		return []string{rel}, os.WriteFile(file, []byte(source), 0o644)
	})
	if err != nil {
		return nil, err
	}
	// A .chezmoiignore can name a file that had no source.
	if _, status := run.Output("chezmoi", "source-path", d.Target); status != 0 {
		_, err := w.Revert(rel)
		return []component.Refusal{{Item: d.Item, Why: "the state repo's .chezmoiignore leaves it out, so chezmoi would never write it"}}, err
	}
	if d.WithSecrets {
		shown := make([]string, len(d.Secrets))
		for i, line := range d.Secrets {
			shown[i] = path.Join("~", strings.TrimPrefix(d.Key, "dotfile:~/")) + ": " + line
		}
		w.Accept(rel, f.secrets, shown)
	}
	return nil, nil
}

// saveNew adds to a new item's .local file what adding the file moves there,
// for FinishAdopting to write the file itself, and returns the .local file
// when there is one to write. A file changed since it was shown is left, with
// its .local file, for the next run.
func (c *Component) saveNew(x component.Executor, env *component.Env, d component.Decision) (written string, err error) {
	f := c.newFiles[d.Target]
	if live, err := os.ReadFile(d.Target); err != nil || !bytes.Equal(live, f.live) {
		x.FailedStep(apps.FilesStep+" "+d.Target, editedMeanwhile)
		return "", nil
	}
	added := f.added(d)
	m := movedLines{live: f.live, undo: func() error { return nil }, targets: f.targets}
	if added.local != "" || added.identity != "" {
		written = filepath.Join(env.Home, companions[strings.TrimPrefix(d.Key, "dotfile:~/")])
		if m.undo, err = SaveLocal(written, added.local, added.identity); err != nil {
			return "", err
		}
	}
	c.moved[d.Target] = m
	return written, nil
}

// Taking is what this Mac's .zshrc or .gitconfig, which chezmoi never wrote,
// has that the state repo's version lacks and that its .local file gets before
// the state repo's version replaces it.
type Taking struct {
	// Local is the .local file, and Loaded whether the state repo's version
	// names it.
	Local  string
	Loaded bool
	// Moves is how many lines that look like secrets go there, and Loses those
	// that can't be moved safely.
	Moves int
	Loses []string
	// KeepsIdentity is whether this Mac's git name or email goes there, and
	// ChangesIdentity whether they change all the same.
	KeepsIdentity, ChangesIdentity bool

	removes         bool
	lines, identity string
}

// Taking returns what a target of the last full Check has to keep, or false
// for nothing.
func (c *Component) Taking(target string) (Taking, bool) {
	t, ok := c.taking[target]
	return t, ok && (t.lines != "" || t.identity != "" || len(t.Loses) > 0 || t.ChangesIdentity)
}

// readTaking works out what taking the state repo's version of a file that
// chezmoi never wrote keeps, removes being whether that version is none.
func readTaking(env *component.Env, rel string, removes bool) (t Taking, err error) {
	data, err := os.ReadFile(filepath.Join(env.Home, rel))
	if err != nil {
		return t, err
	}
	replacement := ""
	if !removes {
		out, errs, status := run.Split("chezmoi", "cat", filepath.Join(env.Home, rel))
		if status != 0 {
			return t, errors.New(run.Failure("chezmoi cat", errs, status))
		}
		replacement = out
	}
	gitconfig := rel == ".gitconfig"
	t.removes = removes
	t.Local, t.Loaded = localFile(rel), strings.Contains(replacement, companions[rel])
	local, err := component.ReadText(filepath.Join(env.Home, companions[rel]))
	if err != nil {
		return t, err
	}
	content := strings.TrimRight(string(data), "\n")
	// What gitleaks would have found must not be lost for want of a scan.
	move, fixed, err := FindSecrets(gitconfig, content)
	if err != nil {
		return t, err
	}
	theirs, mine := lines(replacement), strings.Split(content, "\n")
	has := func(n int) bool { return slices.Contains(theirs, mine[n-1]) }
	move, fixed = slices.DeleteFunc(move, has), slices.DeleteFunc(fixed, has)
	t.Loses = shortened(content, fixed)
	moved := SplitLines(false, move, gitconfig, content)
	if moved != "" && !hasLines(local, moved) {
		t.lines, t.Moves = moved, len(move)
	}
	if gitconfig {
		var kept bool
		if t.identity, kept, err = keepIdentity(env.Home, replacement, withLines(local, moved)); err != nil {
			return t, err
		}
		t.KeepsIdentity, t.ChangesIdentity = kept && t.identity != "", !kept
	}
	return t, nil
}

// KeepLines adds to target's .local file what it has to keep (Taking), as it
// is now, before the state repo's version replaces it, and returns the .local
// file when it has anything to write there.
func (c *Component) KeepLines(env *component.Env, target string) (written string, err error) {
	was, ok := c.taking[target]
	if !ok {
		return "", nil
	}
	rel := strings.TrimPrefix(target, env.Home+"/")
	t, err := readTaking(env, rel, was.removes)
	if err != nil || t.lines == "" && t.identity == "" {
		return "", err
	}
	written = filepath.Join(env.Home, companions[rel])
	_, err = SaveLocal(written, t.lines, t.identity)
	return written, err
}
