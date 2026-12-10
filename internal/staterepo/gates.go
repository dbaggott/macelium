package staterepo

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/secrets"
)

// Findings are what a gate found: a report of them, with no secret in it,
// and each one's fingerprint as secrets.IgnoreFile takes it.
type Findings struct {
	Report       string
	Fingerprints []string
	found        []secrets.Finding
}

// findings returns found as Findings, or nil for none.
func findings(found []secrets.Finding, err error) (*Findings, error) {
	if err != nil || len(found) == 0 {
		return nil, err
	}
	f := &Findings{Report: secrets.Report(found), found: found}
	for _, x := range found {
		if fp := x.Fingerprint(); !slices.Contains(f.Fingerprints, fp) {
			f.Fingerprints = append(f.Fingerprints, fp)
		}
	}
	return f, nil
}

// ScanStaged is gate 1: it scans the index of the working tree root, which
// is what the next commit takes.
func ScanStaged(root string) (*Findings, error) {
	return findings(secrets.Staged(root))
}

// ScanAmended is gate 1 for an amend: it scans everything the amended
// commit would hold, tree, over base, HEAD's parent, or "" for a root
// commit. The index against HEAD would leave out what HEAD's commit already
// holds.
func ScanAmended(root, tree, base string) (*Findings, error) {
	args := []string{"-C", root, "-c", "user.name=macelium", "-c", "user.email=macelium", "commit-tree", tree, "-m", "scan"}
	if base != "" {
		args = append(args, "-p", base)
	}
	commit, status := run.Output("git", args...)
	if status != 0 {
		return nil, fmt.Errorf("git commit-tree in %s failed", root)
	}
	return findings(secrets.Commits(root, tree, "-1", commit))
}

// ScanUnpushed is gate 2: it scans the commits on HEAD that no branch of
// the remote has, or HEAD's whole history when the remote has no branches,
// as on the first push.
func ScanUnpushed(root, remote string) (*Findings, error) {
	revs := []string{"HEAD"}
	refs, status := run.Output("git", "-C", root, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/"+remote+"/")
	if status != 0 {
		return nil, fmt.Errorf("git for-each-ref in %s failed", root)
	}
	if refs != "" {
		revs = append(revs, "--not", "--remotes="+remote)
	}
	return findings(secrets.Commits(root, "HEAD", revs...))
}

// ChezmoiString returns the string at key in chezmoi's data as JSON, or ""
// when it holds none.
func ChezmoiString(data, key string) string {
	var values map[string]any
	_ = json.Unmarshal([]byte(data), &values)
	switch v := values[key].(type) {
	case string:
		return v
	case nil, bool:
		return ""
	default:
		return fmt.Sprint(v)
	}
}
