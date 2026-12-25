package dotfiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/history"
)

// Each case replaces ~/.gitconfig, adds what keepIdentity returns to
// ~/.gitconfig.local, and asks git for the identity outside and inside ~/work.
func TestKeepIdentity(t *testing.T) {
	const (
		loads  = "[include]\n\tpath = ~/.gitconfig.local\n"
		theirs = "[user]\n\tname = Them\n\temail = them@example.com\n"
		mine   = "[user]\n\tname = \"A \\\"B\\\" #C\"\n\temail = me@example.com\n"
		work   = "[includeIf \"gitdir:~/work/\"]\n\tpath = ~/.work\n"
	)
	for _, c := range []struct {
		name, live, replacement, local, xdg, work string
		changes, nothing                          bool
	}{
		{name: "another identity", live: mine, replacement: theirs + loads},
		{name: "a folder's own after it", live: mine + work, replacement: theirs + work + loads},
		{name: "a folder's own the repo lacks", live: mine + work, replacement: theirs + loads},
		{name: "a folder's own before it, which loses", live: work + mine, replacement: theirs + work + loads},
		{name: "a folder's own name, and the same email", live: "[user]\n\tname = Me\n\temail = them@example.com\n" + work, replacement: theirs + work + loads,
			work: "[user]\n\tname = Work\n\temail = work@example.com\n"},
		{name: "only a folder's own", live: work, replacement: work + loads, nothing: true},
		{name: "the same identity", live: theirs + work, replacement: theirs + work + loads, nothing: true},
		{name: "one the .local file has", live: theirs + loads, replacement: theirs + loads, local: mine, nothing: true},
		{name: "a .local file not loaded before", live: mine, replacement: mine + loads, local: theirs},
		{name: "lines the .local file has, then another folder's own", live: mine, replacement: theirs + loads, local: mine + work},
		{name: "one in git's other global config", live: "[core]\n\teditor = vim\n", replacement: theirs + loads, xdg: mine},
		{name: "a version that does not load the .local file", live: mine, replacement: theirs, changes: true},
		{name: "a folder's config that loads the .local file", live: mine + work, replacement: theirs + work + loads, work: theirs + loads, changes: true, nothing: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", "")
			if c.work == "" {
				c.work = "[user]\n\temail = work@example.com\n"
			}
			write := func(rel, text string) { componenttest.Write(t, filepath.Join(home, rel), text) }
			write(".work", c.work)
			write(".gitconfig", c.live)
			write(".gitconfig.local", c.local)
			write(".config/git/config", c.xdg)
			write("work/.keep", "")
			if out, err := exec.Command("git", "init", "-q", filepath.Join(home, "work")).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			identity := func() string {
				var got strings.Builder
				for _, dir := range []string{home, filepath.Join(home, "work")} {
					for _, key := range identityKeys {
						cmd := exec.Command("git", "config", key)
						cmd.Dir, cmd.Env = dir, append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
						out, _ := cmd.Output()
						got.WriteString(strings.TrimSpace(string(out)) + "\n")
					}
				}
				return got.String()
			}
			before := identity()
			lines, ok, err := keepIdentity(home, c.replacement, c.local)
			if err != nil || ok == c.changes || (lines == "") != c.nothing {
				t.Fatalf("keepIdentity = %q, %v, %v", lines, ok, err)
			}
			write(".gitconfig", c.replacement)
			if err := saveLocal(history.New(t.TempDir(), t.TempDir()), filepath.Join(home, ".gitconfig.local"), "", lines); err != nil {
				t.Fatal(err)
			}
			if after := identity(); (after == before) == c.changes {
				t.Errorf("the identity was\n%sand is\n%swith\n%s", before, after, lines)
			}
		})
	}
}

// git reads back the name and email gitconfigWith writes as they were given,
// and a plain one stays unquoted.
func TestGitconfigWithKeepsIdentity(t *testing.T) {
	for _, c := range []struct{ name, email, line string }{
		{name: `Dan "D" B\aggott #1`, email: "a;b@example.com"},
		{name: "Repo Name", email: "repo@example.com", line: "\tname = Repo Name\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			content, err := gitconfigWith("[user]\n\tname = Them\n\temail = them@example.com\n", c.name, c.email)
			if err != nil {
				t.Fatal(err)
			}
			if c.line != "" && !strings.Contains(content, c.line) {
				t.Errorf("gitconfig:\n%s\nwant the line %q", content, c.line)
			}
			file := filepath.Join(t.TempDir(), ".gitconfig")
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]string{"user.name": c.name, "user.email": c.email} {
				out, err := exec.Command("git", "config", "--file", file, "--get", key).Output()
				if err != nil {
					t.Fatalf("git config --get %s: %v\n%s", key, err, content)
				}
				if got := strings.TrimSuffix(string(out), "\n"); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}

// However a gitconfig writes its name and email, git reads the new ones from
// the edited file, and otherwise the settings it had, and its comments stay.
func TestGitconfigWithReadsAsGit(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		{"on the header's line", "# mine\n[user] name = Them\n\temail = them@example.com\n[core]\n\teditor = vim # best",
			"# mine\n[user]\n\tname = Me\n\temail = me@example.com\n[core]\n\teditor = vim # best"},
		{"continued", "[user]\n\t# who\n\tname = Some \\\nOne\n\temail = them@example.com\n\tsigningKey = ABC",
			"[user]\n\t# who\n\tname = Me\n\temail = me@example.com\n\tsigningKey = ABC"},
		{"after a header with a comment", "[user] # me\n\tname = Them", "[user] # me\n\tname = Me"},
		{"in two sections", "[user]\n\tname = A\n\tsigningKey = ABC\n[core]\n\tpager = cat\n[user]\n\tname = B",
			"[user]\n\tsigningKey = ABC\n[core]\n\tpager = cat\n[user]\n\tname = Me"},
		{"neither", "[user]\n\tsigningKey = ABC\n[user \"sub\"]\n\tname = Sub", "[user]\n\tsigningKey = ABC\n[user \"sub\"]\n\tname = Sub"},
		{"right already", "[user]\n  name=Me # me\n  email = \"me@example.com\"", "[user]\n  name=Me # me\n  email = \"me@example.com\""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := gitconfigWith(c.content, "Me", "me@example.com")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("gitconfig:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
	if got, err := gitconfigWith("[user\n", "Me", "me@example.com"); err == nil {
		t.Errorf("a file git can't read became %q", got)
	}
}
