package forge

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const repo = "repos/me/state"

// recorded returns a GitHub whose API answers each path with the testdata
// file named for it, and 404 for any other, signed in as me.
func recorded(t *testing.T, files map[string]string) *GitHub {
	t.Helper()
	return &GitHub{
		api: func(path string) ([]byte, error) {
			name, ok := files[path]
			if !ok {
				return nil, &apiError{404}
			}
			data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			return data, nil
		},
		login: func() (string, error) { return "me", nil },
	}
}

// onMain is the files for a repo that has main: the repo, the branch,
// then more.
func onMain(repoFile string, more map[string]string) map[string]string {
	files := map[string]string{repo: repoFile, repo + "/branches/main": "repo"}
	for k, v := range more {
		files[k] = v
	}
	return files
}

func reasons(blockers []Blocker) []string {
	var out []string
	for _, b := range blockers {
		out = append(out, b.Reason)
	}
	return out
}

func check(t *testing.T, g *GitHub, branch string) []Blocker {
	t.Helper()
	blockers, err := g.PushBlockers("me/state", branch)
	if err != nil {
		t.Fatal(err)
	}
	return blockers
}

const (
	protection = repo + "/branches/main/protection"
	rules      = repo + "/rules/branches/main?per_page=100"
)

func TestClassicPullRequestBlocksAnAdminOnlyWithEnforceAdmins(t *testing.T) {
	g := recorded(t, onMain("repo", map[string]string{protection: "protection-pr", rules: "rules-with-classic"}))
	if got := check(t, g, "main"); len(got) != 0 {
		t.Errorf("enforce_admins off: %q", reasons(got))
	}
	g = recorded(t, onMain("repo", map[string]string{protection: "protection-pr-enforce-admins", rules: "rules-with-classic"}))
	want := []Blocker{{
		"main requires a pull request (branch protection).",
		`In the repo's Settings → Branches, edit main's rule and clear "Require a pull request before merging", or clear "Do not allow bypassing the above settings".`,
	}}
	if got := check(t, g, "main"); !reflect.DeepEqual(got, want) {
		t.Errorf("enforce_admins on: %q", got)
	}
}

// The recorded rules, enforce_admins off, read as for an account they hold,
// which no bypass offers to clear.
func TestClassicStatusChecksLockAndSignaturesBlockAWriter(t *testing.T) {
	for file, want := range map[string]Blocker{
		"protection-status-checks": {"main requires status checks to pass (branch protection).", `In the repo's Settings → Branches, edit main's rule and clear "Require status checks to pass before merging".`},
		"protection-lock":          {"main is locked (branch protection).", `In the repo's Settings → Branches, edit main's rule and clear "Lock branch".`},
		"protection-signatures":    {"main requires signed commits (branch protection).", `In the repo's Settings → Branches, edit main's rule and clear "Require signed commits". macelium's commits are unsigned.`},
	} {
		g := recorded(t, onMain("repo", map[string]string{protection: file, rules: "rules-none"}))
		blockers := g.classicBlockers(protection, "main", false)
		if !reflect.DeepEqual(blockers, []Blocker{want}) {
			t.Errorf("%s: %q", file, blockers)
		}
	}
}

func TestRulesetPullRequestBlocksUnlessBypassedAlwaysOrExempt(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		id      string
		blocked bool
	}{
		{"always", "28850037", false},
		{"exempt", "28850042", false},
		{"pull-requests-only", "28850038", true},
		{"never", "28850039", true},
	} {
		g := recorded(t, onMain("repo", map[string]string{
			rules: "rules-pr-" + tc.mode, repo + "/rulesets/" + tc.id: "ruleset-pr-" + tc.mode,
		}))
		got := check(t, g, "main")
		if !tc.blocked {
			if len(got) != 0 {
				t.Errorf("%s: %q", tc.mode, reasons(got))
			}
			continue
		}
		name := "pr-" + map[string]string{"pull-requests-only": "pull_request", "never": "none"}[tc.mode]
		want := []Blocker{{
			`main requires a pull request (ruleset "` + name + `").`,
			`In Settings → Rules → Rulesets, edit "` + name + `" and remove that rule, or add yourself to its bypass list.`,
		}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q", tc.mode, got)
		}
	}
}

func TestARulesetThatCannotBeReadBlocks(t *testing.T) {
	g := recorded(t, onMain("repo", map[string]string{rules: "rules-pr-always"}))
	if got := reasons(check(t, g, "main")); !reflect.DeepEqual(got, []string{`main requires a pull request (ruleset "#28850037").`}) {
		t.Errorf("%q", got)
	}
}

func TestRulesetMergeQueueBlocks(t *testing.T) {
	g := recorded(t, onMain("repo", map[string]string{rules: "rules-merge-queue", repo + "/rulesets/28850055": "ruleset-restrict"}))
	if got := reasons(check(t, g, "main")); !reflect.DeepEqual(got, []string{`main requires a merge queue (ruleset "restrict").`}) {
		t.Errorf("%q", got)
	}
}

// The restrict ruleset has creation, update, signatures and status
// checks: creation counts only for a branch that doesn't exist, and update
// only for one that does.
func TestRulesetCreationBlocksOnlyABranchNotThereYet(t *testing.T) {
	g := recorded(t, map[string]string{
		repo: "repo", repo + "/rules/branches/new?per_page=100": "rules-new-branch", repo + "/rulesets/28850055": "ruleset-restrict",
	})
	want := []string{
		`new doesn't exist yet, and creating it is restricted (ruleset "restrict").`,
		`new requires signed commits (ruleset "restrict").`,
		`new requires status checks to pass (ruleset "restrict").`,
	}
	got := check(t, g, "new")
	if !reflect.DeepEqual(reasons(got), want) {
		t.Errorf("new branch: %q", reasons(got))
	}
	if !strings.HasSuffix(got[1].Fix, " macelium's commits are unsigned.") {
		t.Errorf("signatures fix %q", got[1].Fix)
	}
	g = recorded(t, onMain("repo", map[string]string{rules: "rules-main-several", repo + "/rulesets/28850055": "ruleset-restrict"}))
	want = []string{
		`main restricts updates (ruleset "restrict").`,
		`main requires signed commits (ruleset "restrict").`,
		`main requires status checks to pass (ruleset "restrict").`,
	}
	if got := reasons(check(t, g, "main")); !reflect.DeepEqual(got, want) {
		t.Errorf("main: %q", got)
	}
}

func TestArchived(t *testing.T) {
	g := recorded(t, onMain("repo-archived", map[string]string{rules: "rules-none"}))
	want := []Blocker{{"The repo is archived.", "Unarchive it in Settings → General."}}
	if got := check(t, g, "main"); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

func TestNoWriteAccess(t *testing.T) {
	g := recorded(t, onMain("repo-no-push", map[string]string{rules: "rules-none"}))
	want := []Blocker{{"Your GitHub account (me) can't push to it.", "Ask the owner for write access, or run macelium setup with a repo you can push to."}}
	if got := check(t, g, "main"); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
}

// The rulesets endpoint returns [] for a branch protected only the classic
// way, so classic protection is read too.
func TestRulesetsEmptyAlongsideClassicProtection(t *testing.T) {
	g := recorded(t, onMain("repo", map[string]string{protection: "protection-pr-enforce-admins", rules: "rules-with-classic"}))
	if got := reasons(check(t, g, "main")); !reflect.DeepEqual(got, []string{"main requires a pull request (branch protection)."}) {
		t.Errorf("%q", got)
	}
}

func TestNothingBlocksAnUnprotectedBranch(t *testing.T) {
	g := recorded(t, onMain("repo", map[string]string{rules: "rules-none"}))
	if got := check(t, g, "main"); len(got) != 0 {
		t.Errorf("%q", reasons(got))
	}
}

func TestTheCheckCannotRunWithoutTheRepo(t *testing.T) {
	g := &GitHub{api: func(string) ([]byte, error) { return nil, errors.New("gh: not signed in") }}
	if blockers, err := g.PushBlockers("me/state", "main"); err == nil {
		t.Errorf("no error, %q", reasons(blockers))
	}
}

func TestForHost(t *testing.T) {
	for host, want := range map[string]Forge{
		"github.com": gitHub, "GitHub.com": gitHub, "git.example.org": nil, "github-work": nil,
	} {
		if got := ForHost(host); got != want {
			t.Errorf("%s: %v", host, got)
		}
	}
}
