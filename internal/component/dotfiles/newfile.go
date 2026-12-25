package dotfiles

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/wording"
)

// gitconfigWith returns a gitconfig with each [user] name and email it sets
// replaced, by git, and no trailing newlines.
func gitconfigWith(content, name, email string) (edited string, err error) {
	// The content can hold secrets, and MkdirTemp's directory is this user's
	// alone.
	dir, err := os.MkdirTemp("", "macelium-gitconfig-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	file := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		return "", err
	}
	for _, set := range []struct{ key, value string }{{"user.name", name}, {"user.email", email}} {
		out, status := run.Capture(nil, "git", "config", "--file", file, "--get-all", set.key)
		// git exits 1 for a key the file does not set. Rewriting a value that is
		// already right would lose its line's layout and comment.
		if status == 1 || status == 0 && out == set.value {
			continue
		}
		if status == 0 {
			out, status = run.Capture(nil, "git", "config", "--file", file, "--replace-all", set.key, set.value)
		}
		if status != 0 {
			return "", errors.New(run.Failure("git config", out, status))
		}
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(text), "\n"), nil
}

// ownerOnly reports whether a file or directory gives no one but its owner
// any access.
func ownerOnly(info os.FileInfo) bool { return info.Mode().Perm()&0o077 == 0 }

// targetsFrom returns the path of a file under the home directory and those of
// the directories it is in there, each a target of chezmoi's, or why chezmoi
// must not write them: a folder it is in is a symlink that adoptable says is
// not a linked folder (linkedFolder), the file is a symlink to anything but a regular file, or one has a
// mode chezmoi would open to more users. A symlink to a folder is adopted
// before the file is written (adoptFolder), giving it the mode of the folder
// it leads to. Where the state repo already has the
// directory managed, from the home directory, or "", it and those above it
// keep their modes.
func targetsFrom(home, managed, rel string, adoptable func(folder string) bool) (targets []string, why string) {
	for at := rel; at != "."; at = filepath.Dir(at) {
		file := filepath.Join(home, at)
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err.Error()
		}
		shown := path.Join("~", at)
		if info.Mode()&os.ModeSymlink != 0 {
			if at == rel && kindOf(file) != linkedTarget || at != rel && !adoptable(file) {
				return nil, shown + " is a symlink, which chezmoi would replace with a copy."
			}
			// Adopting the file gives it the mode of the file the link leads
			// to, with owner write added (sourceNameOf).
			if info, err = os.Stat(file); err != nil {
				return nil, err.Error()
			}
		}
		if managed != "" && (at == managed || strings.HasPrefix(managed, at+"/")) {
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
	// The file's text, a gitconfig's with the state repo's git name and email,
	// without its trailing newlines.
	content string
	state   string
	secrets []int
	// The targets to write once it is added.
	targets []string
	moved   addedFile
	whole   addedFile
}

// addedFile is a new file as it goes into the state repo, and what its .local
// file gets: the lines moved, and what keeps the git identity.
type addedFile struct {
	source, local, identity string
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

// findUnmanaged returns those of rels, files from the home directory, that this
// Mac has and chezmoi neither manages nor is told to ignore, as differs, the
// IDs chezmoi status lists, the inventory's managed files and chezmoi itself
// say. What is in a folder that is a symlink or an external of chezmoi's is
// managed too.
func (inv Files) findUnmanaged(env *component.Env, rels []string, differs map[string]bool) ([]string, error) {
	var found []string
	for _, rel := range rels {
		if paths.IsFile(filepath.Join(env.Home, rel)) && !onlyLoads(env.Home, rel) && !differs[targetID(rel)] && !within(inv.managed, rel) {
			found = append(found, rel)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	skip, err := inv.sourcedElsewhere()
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(rel string) bool { return within(skip, rel) })
	return notRepeated(env.Home, found, inv.managed), nil
}

// notRepeated returns those of rels, which are files, that are neither one of
// managed nor an earlier one of rels by another name: in another letter case,
// through a folder that is a symlink, or as a symlink leading to one.
func notRepeated(home string, rels, managed []string) []string {
	var seen []os.FileInfo
	for _, rel := range managed {
		if info, err := os.Lstat(filepath.Join(home, rel)); rel != "" && err == nil {
			seen = append(seen, info)
		}
	}
	same := func(info os.FileInfo) bool {
		return slices.ContainsFunc(seen, func(s os.FileInfo) bool { return os.SameFile(s, info) })
	}
	rels = slices.DeleteFunc(rels, func(rel string) bool {
		info, err := os.Lstat(filepath.Join(home, rel))
		if err != nil || same(info) {
			return true
		}
		seen = append(seen, info)
		return false
	})
	return slices.DeleteFunc(rels, func(rel string) bool {
		path := filepath.Join(home, rel)
		info, err := os.Stat(path)
		return isLink(path) && err == nil && same(info)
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
	targets, why := targetsFrom(env.Home, managed, rel, c.linkedFolder)
	it := component.Item{
		Component: name, Kind: component.Unlisted, Key: targetID(rel), Noun: component.File,
		Current: wording.Fill("on this {machine}"), Declared: component.NotDeclared, Source: in, Target: target,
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
		it.Scan = component.ScanFailed
		c.newFiles[target] = NewFile{Shown: unreadable}
		return it, mac, nil
	}
	f, movable, changesIdentity, scanned, err := readNew(env, rel)
	if err != nil {
		return it, mac, err
	}
	it.Scan = component.ScanFailed
	if scanned {
		it.Scan = component.Scanned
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
			refuse(wording.Fill("Adding it would change your git name or email on this {machine}."))
		}
		it.Source = filepath.Join(in, source)
	}
	f.targets = targets
	it.Secrets, it.SecretsMove = shortened(f.content, f.secrets), movable
	if note, ok := c.linkNote(env.Home, rel, len(it.Secrets) > 0 && it.SecretsMove || f.KeepsIdentity); ok && mac.CanShare {
		c.linkNotes[target] = note
	}
	c.newFiles[target], c.snapshot[target] = f, f.state
	return it, mac, nil
}

// closestSource returns the source of the closest directory the file rel is in
// that the state repo has, and that directory, from the home directory, or ""
// for the home directory itself.
func closestSource(env *component.Env, rel string) (source, managed string) {
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		if out, status := chezmoi.SourcePath(filepath.Join(env.Home, dir)); status == 0 {
			return out, dir
		}
	}
	return SourceDir(env.Repo), ""
}

// identityData returns the git name and email in the state repo's chezmoi data,
// which a gitconfig it adds gets, and whether it has both.
func identityData(repo string) (name, email string, ok bool) {
	data := staterepo.ChezmoiData(repo)
	name, email = staterepo.ChezmoiString(data, "git_name"), staterepo.ChezmoiString(data, "git_email")
	return name, email, name != "" && email != ""
}

// readNew reads a file the state repo lacks, and works out how it goes into
// the state repo and what its .local file gets, with the lines that look like
// secrets moved there, when movable says they can be, and with them included.
// changesIdentity is whether this Mac's git name or email would change all the
// same, and scanned whether the scan for secrets could be made.
func readNew(env *component.Env, rel string) (f NewFile, movable, changesIdentity, scanned bool, err error) {
	file := filepath.Join(env.Home, rel)
	ft, err := readFileTarget(file)
	if err != nil {
		return f, false, false, false, err
	}
	live := ft.data
	f.state = ft.state()
	local := localOf(rel)
	f.Shown = shownText(live)
	f.content = strings.TrimRight(string(live), "\n")
	if name, email, ok := identityData(env.Repo); ok && rel == gitconfigPath {
		// This can add and remove lines, and the numbers of the lines that look
		// like secrets are those in the state repo's file.
		if f.content, err = gitconfigWith(f.content, name, email); err != nil {
			return f, false, false, false, err
		}
	}
	move, fixed, scanErr := findSecrets(local.syntax, rel, f.content)
	scanned = scanErr == nil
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
		if rel != gitconfigPath {
			*v.to = addedFile{source: asFile(source, live), local: v.local}
			continue
		}
		*v.to = addedFile{source: asFile(source, live), local: v.local}
		text, err := component.ReadText(filepath.Join(env.Home, local.path))
		if err != nil {
			return f, false, false, false, err
		}
		var kept bool
		if v.to.identity, kept, err = keepIdentity(env.Home, source, withLines(text, v.local)); err != nil {
			return f, false, false, false, err
		}
		changesIdentity = changesIdentity || !kept
		f.KeepsIdentity = v.to.identity != ""
	}
	return f, movable, changesIdentity, scanned, nil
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
	if _, status := chezmoi.SourcePath(d.Target); status != 0 {
		_, err := w.Revert(rel)
		return []component.Refusal{{Item: d.Item, Why: "the state repo's .chezmoiignore leaves it out, so chezmoi would never write it"}}, err
	}
	if d.WithSecrets {
		w.Accept(rel, f.secrets, acceptedLines(d))
	}
	return nil, nil
}

// acceptedLines returns how the lines that look like secrets in a decision's
// file are shown when it includes them: each after the file's name.
func acceptedLines(d component.Decision) []string {
	shown := make([]string, len(d.Secrets))
	for i, line := range d.Secrets {
		shown[i] = path.Join("~", homePath(d.Item)) + ": " + line
	}
	return shown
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

// Taking is what a file on this Mac that has a .local file, and that was
// never synced, has that the state repo's version lacks and that its .local file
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

// readTaking works out what taking the state repo's version of a file never
// synced, which holds data, keeps, removes being whether that version is none.
func readTaking(env *component.Env, rel string, data []byte, removes bool) (t Taking, err error) {
	replacement := ""
	if !removes {
		out, errs, status := chezmoi.Cat(filepath.Join(env.Home, rel))
		if status != 0 {
			return t, errors.New(run.Failure("chezmoi cat", strings.TrimRight(errs, "\n"), status))
		}
		replacement = strings.TrimRight(string(out), "\n")
	}
	localFile := localOf(rel)
	t.removes = removes
	t.Local, t.Loaded = localFile.shown(), strings.Contains(replacement, localFile.path)
	local, err := component.ReadText(filepath.Join(env.Home, localFile.path))
	if err != nil {
		return t, err
	}
	content := strings.TrimRight(string(data), "\n")
	// What a scan would have found must not be lost for want of one.
	move, fixed, err := findSecrets(localFile.syntax, rel, content)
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
	data, why, err := c.readShown(target)
	if err != nil {
		return "", err
	}
	if why != "" {
		c.unsaved[target] = true
		return "", nil
	}
	rel := strings.TrimPrefix(target, env.Home+"/")
	t, err := readTaking(env, rel, data, was.removes)
	if err != nil || t.lines == "" && t.identity == "" {
		return "", err
	}
	written = filepath.Join(env.Home, localOf(rel).path)
	return written, saveLocal(rec, written, t.lines, t.identity)
}
