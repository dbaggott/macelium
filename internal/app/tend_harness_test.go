//go:build harness

package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dbaggott/macelium/img"
	"github.com/dbaggott/macelium/internal/component"
)

// tendSession is a harness session whose state repo, pushed, has its
// dotfiles in home/, as a repo setup creates does, and an author in its
// chezmoi data, run as a released macelium.
func tendSession(t *testing.T) (*Run, *bytes.Buffer, string) {
	t.Helper()
	was := releaseBuild
	releaseBuild = func() bool { return true }
	t.Cleanup(func() { releaseBuild = was })
	r, out := harnessSession(t)
	r.Version = "2.0.0"
	t.Setenv("STUB_CHEZMOI_DATA", `{"git_name": "Test", "git_email": "test@example.com"}`)
	state := os.Getenv("STUB_SOURCE_PATH")
	writeFile(t, filepath.Join(state, ".chezmoiroot"), "home\n")
	commitAll(t, state, "dotfiles in home")
	gitIn(t, state, "push", "-q")
	return r, out, state
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", message)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// tendRun runs Tend on the checkout as Connect left it, and returns what it did.
func tendRun(t *testing.T, r *Run) string {
	t.Helper()
	run := r.newRun()
	run.current = true
	run.findCheckout()
	run.tend()
	return run.tended
}

// checkoutChecks runs the checkout's checks, as Connect does, which tendRun
// skips.
func checkoutChecks(r *Run) {
	run := r.newRun()
	run.current = true
	run.findCheckout()
	run.runChecks(true, component.Checkout)
}

// checkoutHead is the checkout's commit, and whether its upstream has it too.
func checkoutHead(t *testing.T, state string) (string, bool) {
	t.Helper()
	local := gitIn(t, state, "rev-parse", "HEAD")
	return local, local == gitIn(t, state, "rev-parse", "@{upstream}")
}

func TestTendWritesMaceliumsFilesAndTheMissingUserFiles(t *testing.T) {
	r, out, state := tendSession(t)
	writeFile(t, filepath.Join(state, "README.md"), "mine\n")
	commitAll(t, state, "readme")
	gitIn(t, state, "push", "-q")
	before, _ := checkoutHead(t, state)

	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	after, pushed := checkoutHead(t, state)
	if after == before || !pushed {
		t.Fatalf("no commit pushed: %s → %s, pushed %v", before, after, pushed)
	}
	if parent := gitIn(t, state, "rev-parse", "HEAD^"); parent != before {
		t.Errorf("more than one commit: HEAD^ %s, want %s", parent, before)
	}
	if subject := gitIn(t, state, "log", "-1", "--format=%s"); subject != "macelium: update its files for 2.0.0" {
		t.Errorf("subject %q", subject)
	}
	changed := gitIn(t, state, "show", "--name-only", "--format=", "HEAD")
	if want := ".macelium/AGENTS.md\n.macelium/README.md\nAGENTS.md\nCLAUDE.md"; changed != want {
		t.Errorf("committed:\n%s\nwant:\n%s", changed, want)
	}
	if got := readFile(t, filepath.Join(state, "README.md")); got != "mine\n" {
		t.Errorf("the user's README.md was changed: %q", got)
	}
	if got := readFile(t, filepath.Join(state, "CLAUDE.md")); got != "@AGENTS.md\n" {
		t.Errorf("CLAUDE.md %q", got)
	}
	guide := readFile(t, filepath.Join(state, ".macelium/AGENTS.md"))
	if !strings.HasPrefix(guide, "> Written by macelium 2.0.0,") || !strings.Contains(guide, "/blob/v2.0.0/README.md") || strings.Contains(guide, versionMark) {
		t.Errorf("guide not stamped with 2.0.0:\n%s", guide)
	}
}

func TestTendCommitsNothingWhenOnlyTheVersionDiffers(t *testing.T) {
	r, out, state := tendSession(t)
	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	before, _ := checkoutHead(t, state)
	r.Version = "2.1.0"
	if got := tendRun(t, r); got != "skipped:up-to-date" {
		t.Errorf("tended %q", got)
	}
	if after, _ := checkoutHead(t, state); after != before {
		t.Error("a commit for a version alone")
	}
	if got := readFile(t, filepath.Join(state, ".macelium/README.md")); !strings.HasPrefix(got, "> Written by macelium 2.0.0,") {
		t.Errorf("stamp changed:\n%s", got)
	}
}

func TestTendRewritesAHandEditAndRestoresADeletedReadme(t *testing.T) {
	r, out, state := tendSession(t)
	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	guide := filepath.Join(state, ".macelium/AGENTS.md")
	want := readFile(t, guide)
	writeFile(t, guide, want+"my edit\n")
	if err := os.Remove(filepath.Join(state, "README.md")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, state, "edits")
	gitIn(t, state, "push", "-q")

	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if got := readFile(t, guide); got != want {
		t.Errorf("hand edit kept:\n%s", got)
	}
	if got := readFile(t, filepath.Join(state, "README.md")); got != userReadme() {
		t.Errorf("README.md not restored:\n%s", got)
	}
	if changed := gitIn(t, state, "show", "--name-only", "--format=", "HEAD"); changed != ".macelium/AGENTS.md\nREADME.md" {
		t.Errorf("committed %q", changed)
	}
}

// hashedReadme returns a README template with the hash macelium would write
// into it.
func hashedReadme(template string) string {
	return strings.Replace(template, readmeHashMark, "<!-- macelium:readme-hash "+readmeHashOf(template)+" -->", 1)
}

func TestTendUpdatesAnUnchangedReadmeAndLeavesAnEditedOne(t *testing.T) {
	for _, c := range []struct {
		name, edit, want string
	}{
		{"unchanged", "", ""},
		{"edited", "my edit\n", "my edit\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, out, state := tendSession(t)
			if got := tendRun(t, r); got != "tended" {
				t.Fatalf("tended %q\n%s", got, out)
			}
			path := filepath.Join(state, "README.md")
			old := hashedReadme("old readme\n" + readmeHashMark + "\n")
			edited := ""
			if c.edit == "" {
				writeFile(t, path, old)
			} else {
				edited = readFile(t, path) + c.edit
				writeFile(t, path, edited)
			}
			commitAll(t, state, "readme before the update")
			gitIn(t, state, "push", "-q")

			want := "tended"
			if c.edit != "" {
				want = "skipped:up-to-date"
			}
			if got := tendRun(t, r); got != want {
				t.Fatalf("tended %q, want %q\n%s", got, want, out)
			}
			got := readFile(t, path)
			if c.edit == "" {
				if got != userReadme() {
					t.Errorf("README.md not updated:\n%s", got)
				}
				if changed := gitIn(t, state, "show", "--name-only", "--format=", "HEAD"); changed != "README.md" {
					t.Errorf("committed %q", changed)
				}
			} else if got != edited {
				t.Errorf("edited README.md changed:\n%s", got)
			}
		})
	}
}

// A README from an earlier macelium has no hash line, so Tend leaves it and
// its images as they are, even when an image is missing or changed.
func TestTendLeavesAReadmeWithoutAHashAndItsImagesAlone(t *testing.T) {
	r, out, state := tendSession(t)
	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	writeFile(t, filepath.Join(state, "README.md"), "# my own readme\n")
	dark := filepath.Join(state, "macelium-flow-dark.png")
	if err := os.Remove(dark); err != nil {
		t.Fatal(err)
	}
	light := filepath.Join(state, "macelium-flow-light.png")
	writeFile(t, light, "changed\n")
	commitAll(t, state, "readme from an earlier macelium")
	gitIn(t, state, "push", "-q")

	if got := tendRun(t, r); got != "skipped:up-to-date" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if got := readFile(t, filepath.Join(state, "README.md")); got != "# my own readme\n" {
		t.Errorf("README.md changed:\n%s", got)
	}
	if _, err := os.Stat(dark); !os.IsNotExist(err) {
		t.Errorf("missing image restored: %v", err)
	}
	if got := readFile(t, light); got != "changed\n" {
		t.Errorf("image changed:\n%s", got)
	}
}

func TestTendWritesTheReadmeImagesAtTheReposRoot(t *testing.T) {
	r, out, state := tendSession(t)
	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if got := readFile(t, filepath.Join(state, "README.md")); got != userReadme() {
		t.Errorf("README.md:\n%s", got)
	}
	for name, want := range map[string]string{
		"macelium-flow-dark.png":  string(img.FlowDark),
		"macelium-flow-light.png": string(img.FlowLight),
		"macelium-way-dark.png":   string(img.WayDark),
		"macelium-way-light.png":  string(img.WayLight),
	} {
		if got := readFile(t, filepath.Join(state, name)); got != want {
			t.Errorf("%s not copied byte for byte", name)
		}
	}
}

func TestTendWritesNoUserFilesWhereChezmoiReadsTheRoot(t *testing.T) {
	r, out, state := tendSession(t)
	if err := os.Remove(filepath.Join(state, ".chezmoiroot")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, state, "dotfiles at the root")
	gitIn(t, state, "push", "-q")

	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if changed := gitIn(t, state, "show", "--name-only", "--format=", "HEAD"); changed != ".macelium/AGENTS.md\n.macelium/README.md" {
		t.Errorf("committed %q", changed)
	}
}

func TestTendSkips(t *testing.T) {
	for _, c := range []struct {
		name, want string
		arrange    func(t *testing.T, r *Run, state string)
	}{
		{"a development build", "skipped:dev", func(t *testing.T, r *Run, state string) {
			releaseBuild = func() bool { return false }
		}},
		{"a newer writer", "skipped:newer", func(t *testing.T, r *Run, state string) {
			writeFile(t, filepath.Join(state, ".macelium/README.md"), "> Written by macelium 3.0.0, which keeps this file up to date.\n")
			commitAll(t, state, "newer")
			gitIn(t, state, "push", "-q")
		}},
		{"unpushed commits", "skipped:unpushed", func(t *testing.T, r *Run, state string) {
			writeFile(t, filepath.Join(state, "Brewfile"), "brew \"wget\"\n")
			commitAll(t, state, "unpushed")
		}},
		{"uncommitted changes to .macelium", "skipped:uncommitted", func(t *testing.T, r *Run, state string) {
			writeFile(t, filepath.Join(state, ".macelium/notes"), "mine\n")
		}},
		{"something staged", "skipped:staged", func(t *testing.T, r *Run, state string) {
			writeFile(t, filepath.Join(state, "Brewfile"), "brew \"wget\"\n")
			gitIn(t, state, "add", "Brewfile")
		}},
		{"a link in .macelium", "skipped:not-a-file", func(t *testing.T, r *Run, state string) {
			target := filepath.Join(t.TempDir(), "outside")
			writeFile(t, target, "mine\n")
			if err := os.MkdirAll(filepath.Join(state, maceliumDir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(state, maceliumDir, "AGENTS.md")); err != nil {
				t.Fatal(err)
			}
			commitAll(t, state, "link")
			gitIn(t, state, "push", "-q")
			t.Cleanup(func() {
				if got := readFile(t, target); got != "mine\n" {
					t.Errorf("wrote through the link: %q", got)
				}
			})
		}},
		{"behind the upstream", "skipped:behind", func(t *testing.T, r *Run, state string) {
			other := filepath.Join(t.TempDir(), "other")
			gitIn(t, state, "clone", "-q", gitIn(t, state, "remote", "get-url", "origin"), other)
			writeFile(t, filepath.Join(other, "Brewfile"), "brew \"wget\"\n")
			commitAll(t, other, "from another Mac")
			gitIn(t, other, "push", "-q")
			gitIn(t, state, "fetch", "-q")
		}},
		{"a failed fetch", "skipped:fetch-failed", func(t *testing.T, r *Run, state string) {
			gitIn(t, state, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
			checkoutChecks(r)
		}},
		{"no upstream, after the checkout's checks", "skipped:no-upstream", func(t *testing.T, r *Run, state string) {
			gitIn(t, state, "branch", "--unset-upstream")
			checkoutChecks(r)
		}},
		{"no author", "skipped:no-author", func(t *testing.T, r *Run, state string) {
			t.Setenv("STUB_CHEZMOI_DATA", `{}`)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, _, state := tendSession(t)
			c.arrange(t, r, state)
			before := gitIn(t, state, "rev-parse", "HEAD")
			status := gitIn(t, state, "status", "--porcelain")
			if got := tendRun(t, r); got != c.want {
				t.Errorf("tended %q, want %q", got, c.want)
			}
			if after := gitIn(t, state, "rev-parse", "HEAD"); after != before {
				t.Error("committed")
			}
			if got := gitIn(t, state, "status", "--porcelain"); got != status {
				t.Errorf("status changed:\n%s\nwas:\n%s", got, status)
			}
		})
	}
}

// rejectPushes has the state repo's remote run hook before it takes a push.
func rejectPushes(t *testing.T, state, hook string) {
	t.Helper()
	remote := gitIn(t, state, "remote", "get-url", "origin")
	writeFile(t, filepath.Join(remote, "hooks/pre-receive"), "#!/bin/bash\n"+hook+"\n")
	if err := os.Chmod(filepath.Join(remote, "hooks/pre-receive"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestTendUndoesItsCommitWhenThePushFails(t *testing.T) {
	r, out, state := tendSession(t)
	rejectPushes(t, state, "exit 1")
	before, _ := checkoutHead(t, state)

	if got := tendRun(t, r); got != "failed" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if after, _ := checkoutHead(t, state); after != before {
		t.Error("the commit was kept")
	}
	if status := gitIn(t, state, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Errorf("left behind:\n%s", status)
	}
}

func TestTendBoundsItsPush(t *testing.T) {
	r, out, state := tendSession(t)
	marker := filepath.Join(t.TempDir(), "still-running")
	rejectPushes(t, state, "sleep 5; touch "+marker)
	defer func(was time.Duration) { tendPushTimeout = was }(tendPushTimeout)
	tendPushTimeout = 500 * time.Millisecond
	before, _ := checkoutHead(t, state)

	started := time.Now()
	if got := tendRun(t, r); got != "failed" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if took := time.Since(started); took > 4*time.Second {
		t.Errorf("took %s", took)
	}
	if after, _ := checkoutHead(t, state); after != before {
		t.Error("the commit was kept")
	}
	time.Sleep(6 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the push's hook outlived the timeout")
	}
}

// signWith has git sign every commit with a program that runs script.
func signWith(t *testing.T, state, script string) {
	t.Helper()
	program := filepath.Join(t.TempDir(), "signer")
	if err := os.WriteFile(program, []byte("#!/bin/bash\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, state, "config", "gpg.program", program)
	gitIn(t, state, "config", "commit.gpgsign", "true")
}

func TestTheScheduledCheckNeverWaitsForASigner(t *testing.T) {
	r, out, state := tendSession(t)
	asked := filepath.Join(t.TempDir(), "asked")
	signWith(t, state, "touch "+asked+"; sleep 20; exit 1")
	if status := r.ScheduledCheck(true); status != 2 {
		t.Errorf("status %d, want 2\n%s", status, out)
	}
	if !strings.Contains(out.String(), " tended=tended notified=yes") {
		t.Errorf("log line:\n%s", out)
	}
	if _, err := os.Stat(asked); err == nil {
		t.Error("the signer was asked")
	}
	if _, pushed := checkoutHead(t, state); !pushed {
		t.Error("the commit was not pushed")
	}
	if status := gitIn(t, state, "status", "--porcelain"); status != "" {
		t.Errorf("left behind:\n%s", status)
	}
}

func TestACommitForTheUsersCommandIsSignedAsGitsConfigSays(t *testing.T) {
	r, out, state := tendSession(t)
	signWith(t, state, `cat >/dev/null; echo "[GNUPG:] SIG_CREATED " >&2; echo signature`)
	run := r.newRun()
	run.current = true
	run.findCheckout()
	if err := run.pushStateFiles(map[string][]byte{"macelium.conf": []byte("contract 1\n# edited\n")}, "edit"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if commit := gitIn(t, state, "cat-file", "commit", "HEAD"); !strings.Contains(commit, "gpgsig signature") {
		t.Errorf("not signed:\n%s", commit)
	}
}

// Tend failing changes nothing the scheduled check finds or says, but what
// tended= says.
func TestATendThatFailsLeavesTheScheduledCheckAsItWas(t *testing.T) {
	r, out, state := tendSession(t)
	rejectPushes(t, state, "exit 1")
	if status := r.ScheduledCheck(true); status != 2 {
		t.Errorf("status %d, want 2\n%s", status, out)
	}
	if !strings.Contains(out.String(), " tended=failed notified=yes") {
		t.Errorf("log line:\n%s", out)
	}
}

// Whether Tend has run before is the repo's history, not what the checkout
// holds: a .macelium/ left empty doesn't count, and one deleted doesn't
// bring back the user's docs it seeded, but README.md always comes back.
func TestTendSeedsTheUserDocsOnlyWhereItNeverCommitted(t *testing.T) {
	r, out, state := tendSession(t)
	if err := os.MkdirAll(filepath.Join(state, maceliumDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if _, err := os.Stat(filepath.Join(state, "README.md")); err != nil {
		t.Errorf("README.md not added with an empty .macelium left in the checkout: %v", err)
	}

	gitIn(t, state, "rm", "-q", "-r", maceliumDir, "README.md", "AGENTS.md")
	commitAll(t, state, "removed")
	gitIn(t, state, "push", "-q")
	if got := tendRun(t, r); got != "tended" {
		t.Fatalf("tended %q\n%s", got, out)
	}
	if got := readFile(t, filepath.Join(state, "README.md")); got != userReadme() {
		t.Errorf("README.md not restored:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(state, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("AGENTS.md added again: %v", err)
	}
}
