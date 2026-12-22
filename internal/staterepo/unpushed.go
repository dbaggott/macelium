package staterepo

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
)

// macTrailer is the trailer naming the Mac a commit came from, on every
// commit macelium makes of its own changes. A commit of changes made by hand
// lacks it, so that Undo is never offered for one.
const macTrailer = "Macelium-Mac"

// ComputerName returns the name the machine goes by, or "" for its host name.
var ComputerName = func() string { return "" }

// computerName returns this Mac's name, on one line, else its host name.
func computerName() string {
	name := ComputerName()
	host, _ := os.Hostname()
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	return cmp.Or(oneLine(name), oneLine(host), "unknown")
}

// UnpushedCommit is a commit the checkout's upstream lacks, as git log
// --oneline shows it.
type UnpushedCommit struct{ ID, Line string }

// Unpushed is the checkout's commits that its upstream, as last fetched,
// lacks, the newest first.
type Unpushed struct {
	Commits []UnpushedCommit
	// Undoable is whether macelium made them all and the files they touch
	// have no uncommitted changes.
	Undoable bool

	root string
}

// FindUnpushed returns the commits of the checkout at root that its upstream
// lacks.
func FindUnpushed(root string) (*Unpushed, error) {
	u := &Unpushed{root: root}
	out, err := u.git("log", "--no-show-signature", "--format=%H%x09%h %s%x09%(trailers:key="+macTrailer+",valueonly,separator=%x2C)", "@{upstream}..HEAD")
	if err != nil || out == "" {
		return u, err
	}
	u.Undoable = true
	for _, line := range strings.Split(out, "\n") {
		id, rest, _ := strings.Cut(line, "\t")
		i := strings.LastIndex(rest, "\t")
		if i < 0 {
			return nil, errors.New("git log printed a line that is no commit: " + line)
		}
		u.Commits = append(u.Commits, UnpushedCommit{id, rest[:i]})
		u.Undoable = u.Undoable && rest[i+1:] != ""
	}
	if !u.Undoable {
		return u, nil
	}
	files, err := u.git("diff", "--name-only", "--no-renames", "-z", "@{upstream}...HEAD")
	if err != nil {
		return u, err
	}
	var touched []string
	for _, f := range strings.Split(files, "\x00") {
		if f != "" {
			touched = append(touched, f)
		}
	}
	dirty, err := Uncommitted(root, touched)
	u.Undoable = len(dirty) == 0
	return u, err
}

// git runs git in the checkout, with no hook, and returns what it printed,
// or that as its error.
func (u *Unpushed) git(args ...string) (string, error) {
	out, errs, status := run.Split("git", append([]string{"-C", u.root, "-c", "core.hooksPath=/dev/null"}, args...)...)
	if status != 0 {
		return "", errors.New(cmp.Or(strings.TrimSpace(out+"\n"+errs), "git "+args[0]+" failed"))
	}
	return out, nil
}

// Undo takes the commits off the branch, and what they changed out of the
// files, leaving every other file as it is.
func (u *Unpushed) Undo() error {
	base, err := u.git("merge-base", "@{upstream}", "HEAD")
	if err != nil {
		return err
	}
	_, err = u.git("reset", "-q", "--keep", base)
	return err
}

// Replay puts the commits on top of those the upstream has gained, if any.
// It replays them in a worktree of its own, so one that fails, as when they
// conflict, leaves the checkout as it was.
func (u *Unpushed) Replay() error {
	if behind, err := u.git("rev-list", "--count", "HEAD..@{upstream}"); err != nil || behind == "0" {
		return err
	}
	upstream, err := u.git("rev-parse", "@{upstream}")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "macelium-replay-")
	if err != nil {
		return err
	}
	tree := filepath.Join(dir, "tree")
	defer func() {
		_, _ = u.git("worktree", "remove", "--force", tree)
		_ = os.RemoveAll(dir)
	}()
	if _, err := u.git("worktree", "add", "-q", "--detach", tree, "HEAD"); err != nil {
		return err
	}
	// Git needs a committer, which this Mac's git config may not name.
	name, err := u.git("log", "--no-show-signature", "-1", "--format=%cn")
	if err != nil {
		return err
	}
	email, err := u.git("log", "--no-show-signature", "-1", "--format=%ce")
	if err != nil {
		return err
	}
	in := &Unpushed{root: tree}
	if _, err := in.git("-c", "user.name="+name, "-c", "user.email="+email, "-c", "rebase.updateRefs=false", "rebase", "-q", "--rebase-merges", upstream); err != nil {
		return err
	}
	replayed, err := in.git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	_, err = u.git("reset", "-q", "--keep", replayed)
	return err
}

// Push scans the commits and pushes them, as Publish does. target names
// where they go, and resume how to go on once a secret found is dealt with.
func (u *Unpushed) Push(ui UI, target, resume string) error {
	branch, err := u.git("symbolic-ref", "-q", "--short", "HEAD")
	if err != nil {
		return err
	}
	remote, err := u.git("config", "--get", "branch."+branch+".remote")
	if err != nil {
		return err
	}
	c := &ChangeSet{Root: u.root, Branch: branch, Remote: remote, ui: ui, target: target, resume: resume}
	return c.Publish(nil)
}
