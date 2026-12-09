package dotfiles

import (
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
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
)

var (
	userHeader = regexp.MustCompile(`^[[:space:]]*\[user\][[:space:]]*$`)
	nameKey    = regexp.MustCompile(`^[[:space:]]*name[[:space:]]*=`)
	emailKey   = regexp.MustCompile(`^[[:space:]]*email[[:space:]]*=`)
)

// gitconfigTemplate returns a gitconfig as a chezmoi template: its [user]
// name and email read the state repo's values, any {{ in it stays literal,
// and it loads ~/.gitconfig.local last.
func gitconfigTemplate(content string) string {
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
	return localOf(gitconfigPath).loadedBy(strings.Join(out, "\n"))
}

// ownerOnly reports whether a file or directory gives no one but its owner
// any access.
func ownerOnly(info os.FileInfo) bool { return info.Mode().Perm()&0o077 == 0 }

// targetsFrom returns the path of a file under the home directory and those of
// the directories it is in there, each a target of chezmoi's, or why chezmoi
// must not write them: one is a symlink, which chezmoi would replace, or has a
// mode chezmoi would open to more users. Where the state repo already has the
// directory managed, from the home directory, or "", it and those above it
// keep their modes.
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
		// What chezmoi gives a target marked private, and one not.
		private, mode := os.FileMode(0o600), os.FileMode(0o644)
		if info.IsDir() || info.Mode()&0o111 != 0 {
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

// saveLocal adds lines, which can hold secrets, to a .local file that does not
// have them, then last at its end, leaving it mode 0600.
func saveLocal(rec *history.Record, path, lines, last string) error {
	if lines == "" && last == "" {
		return nil
	}
	text, err := component.ReadText(path)
	if err != nil {
		return err
	}
	if hasLines(text, lines) {
		lines = ""
	}
	if add := joinText(lines, last); add != "" {
		if err := appendLines(rec, path, strings.Split(add, "\n"), true); err != nil {
			return err
		}
	}
	return os.Chmod(path, 0o600)
}

// NewFile is a file on this Mac that the state repo lacks, as the last full
// Check read it.
type NewFile struct {
	// Shown is what its screen shows of it (shownText).
	Shown string
	// Loader names what adding it puts at its end to load its .local file, or
	// is "" for nothing, and KeepsIdentity is whether that file gets this Mac's
	// git name or email.
	Loader        string
	KeepsIdentity bool
	// Unscanned is whether gitleaks could not scan it.
	Unscanned bool

	// The file's text, without its trailing newlines.
	content string
	state   string
	secrets []int
	// The targets to write once it is added.
	targets []string
	moved   addedFile
	whole   addedFile
}

// addedFile is a new file as it goes into the state repo, as a chezmoi template
// or not, and what its .local file gets: the lines moved, and what keeps the git
// identity.
type addedFile struct {
	source          string
	template        bool
	local, identity string
}

// asFile returns text, what goes into the state repo, as a file: live, this
// Mac's own bytes, when text is all that live holds but its trailing newlines,
// and else text and a newline.
func asFile(text string, live []byte) string {
	if text == strings.TrimRight(string(live), "\n") {
		return string(live)
	}
	return text + "\n"
}

// NewFile returns the file of a new item, when the last Check was full.
func (c *Component) NewFile(target string) (NewFile, bool) {
	f, ok := c.newFiles[target]
	return f, ok
}

// isNew reports whether an item is a file the state repo lacks.
func isNew(item component.Item) bool { return item.Kind == component.Unlisted }

// findUnmanaged returns those of rels, files from the home directory, that this Mac has and chezmoi neither
// manages nor is told to ignore, as differs, the IDs chezmoi status lists,
// managed, the files and symlinks it manages, and chezmoi itself say. What is in
// a folder that is a symlink or an external of chezmoi's is managed too.
func findUnmanaged(env *component.Env, rels []string, differs map[string]bool, managed []string) ([]string, error) {
	var found []string
	for _, rel := range rels {
		if paths.IsFile(filepath.Join(env.Home, rel)) && !differs[targetID(rel)] && !within(managed, rel) {
			found = append(found, rel)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	// An ignored directory, and an external git repo, are listed without what
	// they hold.
	for _, args := range [][]string{{"ignored"}, {"managed", "--include=externals"}} {
		out, errs, status := run.Split("chezmoi", args...)
		if status != 0 {
			return nil, errors.New(run.Failure("chezmoi "+strings.Join(args, " "), errs, status))
		}
		skip := strings.Split(out, "\n")
		found = slices.DeleteFunc(found, func(rel string) bool { return within(skip, rel) })
	}
	return notRepeated(env.Home, found, managed), nil
}

// notRepeated returns those of rels, which are files, that are neither one of
// managed nor an earlier one of rels by another name: in another letter case, or
// through a folder that is a symlink.
func notRepeated(home string, rels, managed []string) []string {
	var seen []os.FileInfo
	for _, rel := range managed {
		if info, err := os.Lstat(filepath.Join(home, rel)); rel != "" && err == nil {
			seen = append(seen, info)
		}
	}
	return slices.DeleteFunc(rels, func(rel string) bool {
		info, err := os.Lstat(filepath.Join(home, rel))
		if err != nil || slices.ContainsFunc(seen, func(s os.FileInfo) bool { return os.SameFile(s, info) }) {
			return true
		}
		seen = append(seen, info)
		return false
	})
}

// within reports whether rel is one of the paths listed, or in one of them.
func within(listed []string, rel string) bool {
	return slices.ContainsFunc(listed, func(p string) bool { return p != "" && strings.HasPrefix(rel+"/", p+"/") })
}

// inspectNew returns the item of a file the state repo lacks, and this Mac's
// entry for it. With full, it reads what adding it would do, and the item's
// Source is the file's own. Otherwise it is that of a directory the file is in.
func (c *Component) inspectNew(env *component.Env, rel string, full bool) (component.Item, component.Entry, error) {
	target := filepath.Join(env.Home, rel)
	in, managed := closestSource(env, rel)
	targets, why := targetsFrom(env.Home, managed, rel)
	it := component.Item{
		Component: name, Kind: component.Unlisted, Key: targetID(rel), Noun: component.File,
		Current: "on this Mac", Declared: component.NotDeclared, Source: in, Target: target,
		Summary: path.Join("~", rel) + " (not in the state repo)", Alone: true, LocalFile: localOf(rel).shown(),
	}
	mac := component.Entry{ID: it.Key, Value: it.Current, Stays: true, CanShare: why == "", Ignore: ignored.Dotfile(rel)}
	refuse := func(why string) {
		mac.CanShare, it.Description = false, "macelium can't add this file. "+why
	}
	if why != "" {
		refuse(why)
	}
	if !full {
		return it, mac, nil
	}
	if _, err := os.ReadFile(target); errors.Is(err, os.ErrPermission) {
		refuse("You don't have permission to read it.")
		c.newFiles[target] = NewFile{Shown: unreadable, Unscanned: true}
		return it, mac, nil
	}
	f, movable, changesIdentity, err := readNew(env, rel)
	if err != nil {
		return it, mac, err
	}
	if why == "" {
		// Moving lines out never leaves a file blank, as it then loads its
		// .local file, so either version has this name.
		source, err := sourceNameOf(env.Home, rel, managed, f.whole)
		switch {
		case err != nil:
			return it, mac, err
		case source == "":
			refuse("It holds only blank space, which chezmoi doesn't keep.")
		case changesIdentity:
			refuse("Adding it would change your git name or email on this Mac.")
		}
		it.Source = filepath.Join(in, source)
	}
	f.targets = targets
	it.Secrets, it.SecretsMove = shortened(f.content, f.secrets), movable
	c.newFiles[target], c.snapshot[target] = f, f.state
	return it, mac, nil
}

// closestSource returns the source of the closest directory the file rel is in
// that the state repo has, and that directory, from the home directory, or ""
// for the home directory itself.
func closestSource(env *component.Env, rel string) (source, managed string) {
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		if out, status := run.Output("chezmoi", "source-path", filepath.Join(env.Home, dir)); status == 0 {
			return out, dir
		}
	}
	return sourceDir(env.Repo), ""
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
	file := filepath.Join(env.Home, rel)
	live, err := os.ReadFile(file)
	if err != nil {
		return f, false, false, err
	}
	info, err := os.Stat(file)
	if err != nil {
		return f, false, false, err
	}
	f.state = fileState(info.Mode(), live)
	local := localOf(rel)
	f.Shown = shownText(live)
	f.content = strings.TrimRight(string(live), "\n")
	move, fixed, scanErr := findSecrets(local.syntax, f.content)
	f.Unscanned = scanErr != nil
	f.secrets = append(move, fixed...)
	slices.Sort(f.secrets)
	movable = len(fixed) == 0 && local.path != ""
	if local.loadedBy(f.content) != f.content {
		f.Loader = local.loader()
	}

	for _, v := range []struct {
		to      *addedFile
		content string
		local   string
	}{
		{&f.whole, f.content, ""},
		{&f.moved, splitLines(true, f.secrets, local.syntax, f.content), splitLines(false, f.secrets, local.syntax, f.content)},
	} {
		source := local.loadedBy(v.content)
		written, template := source, rel == gitconfigPath && identityData(env.Repo)
		if template {
			source = gitconfigTemplate(v.content)
			// This Mac's own chezmoi config can change the data.
			data, _ := run.Output("chezmoi", "data", "--format", "json")
			written = gitconfigWith(v.content, staterepo.ChezmoiString(data, "git_name"), staterepo.ChezmoiString(data, "git_email"), "{{")
		}
		*v.to = addedFile{source: asFile(source, live), template: template, local: v.local}
		if rel != gitconfigPath {
			continue
		}
		text, err := component.ReadText(filepath.Join(env.Home, local.path))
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
	ignored, err := gitIgnores(env.Repo, rel)
	if err != nil {
		return nil, err
	}
	if ignored {
		return []component.Refusal{{Item: d.Item, Why: "git ignores " + rel + ", so it would never be committed"}}, nil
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
	source := f.added(d).source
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

// gitIgnores reports whether git ignores the file rel in the checkout repo.
func gitIgnores(repo, rel string) (bool, error) {
	// The ./ keeps git from reading a leading : as more than a name.
	out, status := run.Capture(nil, "git", "-C", repo, "check-ignore", "--quiet", "--", "./"+rel)
	if status != 0 && status != 1 {
		return false, errors.New(run.Failure("git check-ignore", out, status))
	}
	return status == 0, nil
}

// saveNew adds to a new item's .local file what adding the file moves there,
// for WriteFiles to write the file itself, and returns the .local file when
// there is one to write. A file changed since it was shown is left, with its
// .local file, for the next run.
func (c *Component) saveNew(rec *history.Record, env *component.Env, d component.Decision) (written string, err error) {
	if !c.asShown(d.Target) {
		c.unsaved[d.Target] = true
		return "", nil
	}
	added := c.newFiles[d.Target].added(d)
	if added.local == "" && added.identity == "" {
		return "", nil
	}
	written = filepath.Join(env.Home, localOf(homePath(d.Item)).path)
	return written, saveLocal(rec, written, added.local, added.identity)
}

// Taking is what a file on this Mac that has a .local file, and that chezmoi
// never wrote, has that the state repo's version lacks and that its .local file
// gets before the state repo's version replaces it.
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
	localFile := localOf(rel)
	t.removes = removes
	t.Local, t.Loaded = localFile.shown(), strings.Contains(replacement, localFile.path)
	local, err := component.ReadText(filepath.Join(env.Home, localFile.path))
	if err != nil {
		return t, err
	}
	content := strings.TrimRight(string(data), "\n")
	// What gitleaks would have found must not be lost for want of a scan.
	move, fixed, err := findSecrets(localFile.syntax, content)
	if err != nil {
		return t, err
	}
	theirs, mine := lines(replacement), strings.Split(content, "\n")
	has := func(n int) bool { return slices.Contains(theirs, mine[n-1]) }
	move, fixed = slices.DeleteFunc(move, has), slices.DeleteFunc(fixed, has)
	t.Loses = shortened(content, fixed)
	moved := splitLines(false, move, localFile.syntax, content)
	if moved != "" && !hasLines(local, moved) {
		t.lines, t.Moves = moved, len(move)
	}
	if rel == gitconfigPath {
		var kept bool
		if t.identity, kept, err = keepIdentity(env.Home, replacement, withLines(local, moved)); err != nil {
			return t, err
		}
		t.KeepsIdentity, t.ChangesIdentity = kept && t.identity != "", !kept
	}
	return t, nil
}

// KeepLines adds to target's .local file what it has to keep (Taking), before
// the state repo's version replaces it, and returns the .local file when it
// has anything to write there. A target edited since it was shown is left,
// with its .local file, for the next run.
func (c *Component) KeepLines(rec *history.Record, env *component.Env, target string) (written string, err error) {
	was, ok := c.taking[target]
	if !ok {
		return "", nil
	}
	if !c.asShown(target) {
		c.unsaved[target] = true
		return "", nil
	}
	rel := strings.TrimPrefix(target, env.Home+"/")
	t, err := readTaking(env, rel, was.removes)
	if err != nil || t.lines == "" && t.identity == "" {
		return "", err
	}
	written = filepath.Join(env.Home, localOf(rel).path)
	return written, saveLocal(rec, written, t.lines, t.identity)
}
