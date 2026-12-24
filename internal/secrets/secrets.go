// Package secrets finds what look like secrets in text and in a git repo's
// changes, with betterleaks's rules and macelium's own in rules.toml.
package secrets

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/betterleaks/betterleaks/v2/config"
	"github.com/betterleaks/betterleaks/v2/report"
	"github.com/betterleaks/betterleaks/v2/scan"
	"github.com/betterleaks/betterleaks/v2/sources"
	"github.com/betterleaks/betterleaks/v2/sources/gitpatch"
)

//go:embed rules.toml
var rules string

// scanner is built once, on first use: loading betterleaks's rules costs
// several times what scanning a dotfile does.
var scanner = sync.OnceValues(func() (*scan.Scanner, error) {
	cfg, err := config.ParseTOMLString(rules, "rules.toml")
	if err != nil {
		return nil, fmt.Errorf("macelium's secret scan rules do not load: %w", err)
	}
	return scan.New(cfg)
})

// A Finding is a secret found on a range of lines, both ends included, from 1.
type Finding struct {
	Rule string
	// File is the path in the repo, and Commit the commit that adds it, ""
	// for a file's content, or for staged changes.
	File, Commit string
	// First and Last are 0 when the file itself is the secret, as a key file.
	First, Last int
	// Line is the line the secret is on, or lines, with the secret masked.
	Line string
}

// Fingerprint is how the IgnoreFile names the finding: its file, rule and
// first line, with no commit, so it holds for that line in any commit.
func (f Finding) Fingerprint() string {
	return fmt.Sprintf("%s:%s:%d", f.File, f.Rule, f.First)
}

// InFile returns what look like secrets in text, the content of the file at
// path, which some rules go by, as they do in a patch. path is from the home
// folder or the repo's root.
func InFile(path, text string) ([]Finding, error) {
	return find(&sources.Reader{Content: strings.NewReader(text), Attributes: map[string]string{sources.AttrPath: path}})
}

// InPatch returns what look like secrets in the lines a patch adds, as
// `git diff` or `git log -p` prints it.
func InPatch(patch io.Reader) ([]Finding, error) {
	return find(&gitpatch.GitDiff{Content: patch})
}

func find(source sources.Source) ([]Finding, error) {
	s, err := scanner()
	if err != nil {
		return nil, err
	}
	var found []Finding
	_, err = s.Scan(context.Background(), source, func(f report.Finding) error {
		// Redacting masks the secret wherever it occurs, as in the path or
		// the commit's ID, so only the line is taken from the redacted copy.
		found = append(found, Finding{
			Rule:   f.RuleID,
			File:   f.Location.Path,
			Commit: f.Attr(sources.AttrGitSHA),
			First:  f.Location.StartLine,
			Last:   f.Location.EndLine,
			Line:   strings.TrimSpace(f.RedactedCopy(100).Match.Line),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Scan finds them in no set order.
	slices.SortFunc(found, func(a, b Finding) int {
		return cmp.Or(strings.Compare(a.Commit, b.Commit), strings.Compare(a.File, b.File),
			cmp.Compare(a.First, b.First), strings.Compare(a.Rule, b.Rule))
	})
	return found, nil
}

// Report describes findings for a person to read, a block each, with no
// secret in it.
func Report(findings []Finding) string {
	blocks := make([]string, len(findings))
	for i, f := range findings {
		lines := []string{"Finding:     " + f.Line, "RuleID:      " + f.Rule}
		if f.File != "" {
			lines = append(lines, "File:        "+f.File)
		}
		lines = append(lines, fmt.Sprintf("Line:        %d", f.First))
		if f.Commit != "" {
			lines = append(lines, "Commit:      "+f.Commit)
		}
		if f.File != "" {
			lines = append(lines, "Fingerprint: "+f.Fingerprint())
		}
		blocks[i] = strings.Join(lines, "\n")
	}
	return strings.Join(blocks, "\n\n")
}
