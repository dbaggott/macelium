package staterepo

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
)

// The exit status gitleaks is told to give when it finds a secret, apart
// from the 1 it gives when it fails.
const foundStatus = 3

// Findings are what a gate found: gitleaks's report of them, redacted, and
// each one's fingerprint as .gitleaksignore takes it, with no commit, so it
// holds for the file's line in any commit.
type Findings struct {
	Report       string
	Fingerprints []string
	located      []finding
}

// finding is where a gate found a secret, and its fingerprint.
type finding struct {
	file string
	Lines
	fingerprint string
}

// ScanFailure is a scan gitleaks failed to make, with what it printed.
type ScanFailure struct{ Root, Output string }

func (e *ScanFailure) Error() string { return "gitleaks failed scanning " + e.Root }

// ScanStaged is gate 1: it scans the index of the working tree root, which
// is what the next commit takes.
func ScanStaged(root string) (*Findings, error) {
	return scan(root, "--pre-commit", "--staged")
}

// ScanAmended is gate 1 for an amend: it scans everything the amended
// commit would hold over base, HEAD's parent, or "" for a root commit. The
// index against HEAD would leave out what HEAD's commit already holds.
func ScanAmended(root, tree, base string) (*Findings, error) {
	args := []string{"-C", root, "-c", "user.name=macelium", "-c", "user.email=macelium", "commit-tree", tree, "-m", "scan"}
	if base != "" {
		args = append(args, "-p", base)
	}
	commit, status := run.Output("git", args...)
	if status != 0 {
		return nil, fmt.Errorf("git commit-tree in %s failed", root)
	}
	return scan(root, "--log-opts=-1 "+commit)
}

// ScanUnpushed is gate 2: it scans the commits on HEAD that no branch of
// the remote has, or HEAD's whole history when the remote has no branches,
// as on the first push.
func ScanUnpushed(root, remote string) (*Findings, error) {
	logOpts := "HEAD"
	refs, status := run.Output("git", "-C", root, "for-each-ref", "--count=1", "--format=%(refname)", "refs/remotes/"+remote+"/")
	if status != 0 {
		return nil, fmt.Errorf("git for-each-ref in %s failed", root)
	}
	if refs != "" {
		logOpts = "HEAD --not --remotes=" + remote
	}
	return scan(root, "--log-opts="+logOpts)
}

// Lines is a range of a text's lines, both ends included, from 1.
type Lines struct{ First, Last int }

// ScanText returns the lines of text that gitleaks finds secrets on. It
// reads no allowlist, and is no gate: what it passes is scanned again once
// staged.
func ScanText(text string) ([]Lines, error) {
	dir, err := os.MkdirTemp("", "macelium-gitleaks-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	report := filepath.Join(dir, "report.json")
	// From dir, where there is no .gitleaksignore for it to read.
	out, status := run.CaptureIn(dir, strings.NewReader(text), "gitleaks", "stdin", "--no-banner", "--redact",
		"--log-level", "warn", "--exit-code", fmt.Sprint(foundStatus), "--report-format", "json", "--report-path", report)
	switch status {
	case 0:
		return nil, nil
	case foundStatus:
	default:
		return nil, errors.New(run.Failure("gitleaks stdin", out, status))
	}
	data, err := os.ReadFile(report)
	if err != nil {
		return nil, err
	}
	var found []struct{ StartLine, EndLine int }
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, err
	}
	lines := make([]Lines, len(found))
	for i, f := range found {
		lines[i] = Lines{f.StartLine, f.EndLine}
	}
	return lines, nil
}

// scan runs gitleaks git with mode's arguments on root, from root and
// reading the allowlist at root, and returns its findings, or nil for none.
func scan(root string, mode ...string) (*Findings, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "macelium-gitleaks-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	report := filepath.Join(dir, "report.json")
	args := append([]string{"git"}, mode...)
	args = append(args, "--no-banner", "--redact", "--verbose", "--log-level", "warn",
		"--exit-code", fmt.Sprint(foundStatus), "--gitleaks-ignore-path", root,
		"--report-format", "json", "--report-path", report, root)
	out, status := run.CaptureIn(root, nil, "gitleaks", args...)
	switch status {
	case 0:
		return nil, nil
	case foundStatus:
	default:
		return nil, &ScanFailure{root, out}
	}
	data, err := os.ReadFile(report)
	if err != nil {
		return nil, fmt.Errorf("gitleaks found secrets in %s and wrote no report of them: %v", root, err)
	}
	var found []struct {
		File, RuleID       string
		StartLine, EndLine int
	}
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, fmt.Errorf("gitleaks's report on %s does not parse: %v", root, err)
	}
	f := &Findings{Report: strings.TrimRight(out, "\n")}
	seen := map[string]bool{}
	for _, x := range found {
		fp := fmt.Sprintf("%s:%s:%d", x.File, x.RuleID, x.StartLine)
		f.located = append(f.located, finding{x.File, Lines{x.StartLine, x.EndLine}, fp})
		if !seen[fp] {
			seen[fp] = true
			f.Fingerprints = append(f.Fingerprints, fp)
		}
	}
	return f, nil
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
