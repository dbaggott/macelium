package secrets

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
)

// IgnoreFile is the file, at a repo's root, that names the findings to pass
// over, a fingerprint a line, as gitleaks writes them: file:rule:line, or
// commit:file:rule:line for one commit's alone.
const IgnoreFile = ".gitleaksignore"

// The patch options every scan gives git, so that no config of the user's
// changes what it prints: color, an external diff, a textconv filter, other
// prefixes, or renames, which would leave a renamed file's lines unscanned.
var patchOptions = []string{"-U0", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames",
	"--src-prefix=a/", "--dst-prefix=b/", "--submodule=short"}

// editOptions are what Edit gives git besides.
var editOptions []string

// Staged returns what look like secrets in what the index of the repo at
// root adds, passing over those its staged IgnoreFile names.
func Staged(root string) ([]Finding, error) {
	return inRepo(root, ":", append([]string{"diff", "--cached"}, patchOptions...))
}

// Commits returns what look like secrets in what the commits revs select,
// as git log takes them, add, passing over those the IgnoreFile in commit
// or tree at names. A merge's own changes, as in resolving a conflict, are
// not scanned, as gitleaks's were not. The log options override any config
// that would leave out the root commit's patch or shorten a commit's ID.
func Commits(root, at string, revs ...string) ([]Finding, error) {
	args := append([]string{"log", "-p", "--root", "--pretty=medium", "--no-abbrev-commit", "--no-decorate", "--no-show-signature",
		"--diff-merges=off"}, patchOptions...)
	return inRepo(root, at+":", append(append(args, revs...), "--"))
}

func inRepo(root, ignoreAt string, gitArgs []string) ([]Finding, error) {
	found, err := inRepoUnwrapped(root, ignoreAt, gitArgs)
	if err != nil {
		return nil, fmt.Errorf("could not scan %s for secrets: %w", root, err)
	}
	return found, nil
}

func inRepoUnwrapped(root, ignoreAt string, gitArgs []string) ([]Finding, error) {
	ignored, err := ignoreList(root, ignoreAt)
	if err != nil {
		return nil, err
	}
	patch, errs, status := run.Split("git", append([]string{"-C", root}, gitArgs...)...)
	if status != 0 {
		return nil, errors.New(run.Failure("git "+strings.Join(gitArgs, " "), errs, status))
	}
	found, err := InPatch(strings.NewReader(patch + "\n"))
	if err != nil {
		return nil, err
	}
	var kept []Finding
	for _, f := range found {
		if !ignored[f.Fingerprint()] && !ignored[f.Commit+":"+f.Fingerprint()] {
			kept = append(kept, f)
		}
	}
	return kept, nil
}

// ignoreList returns the fingerprints the IgnoreFile at prefix, a tree-ish
// and a colon, or a colon alone for the index's, names.
func ignoreList(root, prefix string) (map[string]bool, error) {
	object := prefix + IgnoreFile
	if _, status := run.Output("git", "-C", root, "cat-file", "-e", object); status != 0 {
		return nil, nil
	}
	text, errs, status := run.Split("git", "-C", root, "cat-file", "blob", object)
	if status != 0 {
		return nil, errors.New(run.Failure("git cat-file blob "+object, errs, status))
	}
	ignored := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			ignored[line] = true
		}
	}
	return ignored, nil
}

// Edit returns what look like secrets in the lines that the file to adds
// over the file from, as the repo at root would commit to at rel: by to's
// line numbers, passing over those the repo's staged IgnoreFile names.
func Edit(root, rel, from, to string) ([]Finding, error) {
	found, err := inEdit(root, rel, from, to)
	if err != nil {
		return nil, fmt.Errorf("could not scan %s for secrets: %w", to, err)
	}
	return found, nil
}

func inEdit(root, rel, from, to string) ([]Finding, error) {
	ignored, err := ignoreList(root, ":")
	if err != nil {
		return nil, err
	}
	args := append(append([]string{"diff", "--no-index"}, patchOptions...), editOptions...)
	// git diff --no-index exits 1 when the files differ.
	patch, errs, status := run.Split("git", append(args, "--", from, to)...)
	if status > 1 {
		return nil, errors.New(run.Failure("git diff --no-index", errs, status))
	}
	found, err := InPatch(strings.NewReader(asCommitted(patch, rel) + "\n"))
	if err != nil {
		return nil, err
	}
	var kept []Finding
	for _, f := range found {
		if !ignored[f.Fingerprint()] {
			kept = append(kept, f)
		}
	}
	return kept, nil
}

// asCommitted returns patch, git diff's of one file, with the file named rel
// on both sides, as the repo would commit it, so that rules and allowlists
// that go by path judge it as they judge the commit.
func asCommitted(patch, rel string) string {
	lines := strings.Split(patch, "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "@@"):
			return strings.Join(lines, "\n")
		case strings.HasPrefix(line, "diff --git "):
			lines[i] = "diff --git a/" + rel + " b/" + rel
		case strings.HasPrefix(line, "--- "):
			lines[i] = "--- a/" + rel
		case strings.HasPrefix(line, "+++ "):
			lines[i] = "+++ b/" + rel
		}
	}
	return strings.Join(lines, "\n")
}
