package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestShellQuoteIsBashsPrintfQ(t *testing.T) {
	for _, s := range []string{
		"", "plain", "two words", "`git fetch` exited 128: fatal: it's gone", "a=b,c:d", "~home", "#hash", "x~y#z",
		"tab\there", "line\nbreak", `back\slash "quoted" $var *glob? [x] {y} (z) <a> |&; !^`, "ünïcode",
		"Homebrew → upgrades — it's\\ \x1b\a\v\x7f",
	} {
		cmd := exec.Command("/bin/bash", "-c", `printf %q "$1"`, "_", s)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		want, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := shellQuote(s); got != string(want) {
			t.Errorf("shellQuote(%q) = %s, bash gives %s", s, got, want)
		}
	}
}

func TestParseStateRepoTakesOwnerRepoOrAGitURL(t *testing.T) {
	for _, c := range []struct {
		arg                     string
		ok, github              bool
		host, repoPath, url, nm string
	}{
		{"me/state", true, true, "github.com", "me/state", "https://github.com/me/state", "me/state"},
		{"me/state.git", true, true, "github.com", "me/state", "https://github.com/me/state", "me/state"},
		{"git@github.com:Me/State.git", true, true, "github.com", "Me/State", "git@github.com:Me/State.git", "Me/State"},
		{"https://git.example.org/me/state.git", true, false, "git.example.org", "me/state", "https://git.example.org/me/state.git", "https://git.example.org/me/state.git"},
		{"ssh://git@git.example.org:2222/me/state", true, false, "git.example.org", "me/state", "ssh://git@git.example.org:2222/me/state", "ssh://git@git.example.org:2222/me/state"},
		{"state", false, false, "", "", "", ""},
		{"https://github.com/me/state/extra", false, true, "", "", "", ""},
		{"ftp://git.example.org/me/state", false, false, "", "", "", ""},
	} {
		r, ok := parseStateRepo(c.arg)
		if ok != c.ok {
			t.Errorf("%s: ok %v", c.arg, ok)
			continue
		}
		if ok && (r.github != c.github || r.host != c.host || r.repoPath != c.repoPath || r.url != c.url || r.name != c.nm) {
			t.Errorf("%s: got %+v", c.arg, r)
		}
	}
	r, _ := parseStateRepo("me/state")
	if !r.names("git@github.com:ME/STATE.git") || r.names("https://github.com/me/other") {
		t.Error("names compares GitHub's paths in any case, and only them")
	}
}

func TestBrewFailureHintsNameAppManagementAndTheLeftoverCopy(t *testing.T) {
	cases := []struct {
		name   string
		output []string
		want   []string
	}{
		{"an unrelated failure", []string{"Upgrading wget", "Error: wget: Download failed"}, nil},
		{"a refused delete", []string{
			"chown: /Applications/Shottr.app/Contents: Operation not permitted",
			"Error: shottr: Permission denied @ apply2files - /Applications/Shottr.app/Contents/CodeResources",
		}, []string{"App Management"}},
		{"a leftover copy", []string{
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
		}, []string{"mv /opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app ~/.Trash/"}},
		{"two leftover copies, one twice", []string{
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
			"Error: tom: It seems there is already an App at '/opt/homebrew/Caskroom/tom/1.0/Tom's App.app'.",
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
		}, []string{"Shottr.app ~/.Trash/", `Tom\'s\ App.app ~/.Trash/`}},
		{"a permission failure outside /Applications", []string{
			"Error: Permission denied @ rb_sysopen - /opt/homebrew/var/x",
			"xattr: /System/Applications/Mail.app: Operation not permitted",
			"chown: /Users/me/Applications/x.app: Operation not permitted",
		}, nil},
	}
	for _, c := range cases {
		got := brewFailureHints(c.output, func() string { return "Ghostty" })
		if len(got) != len(c.want) {
			t.Errorf("%s: hints %q, want %d", c.name, got, len(c.want))
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: hint %q lacks %q", c.name, got[i], w)
			}
		}
	}
}
