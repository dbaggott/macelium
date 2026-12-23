package dotfiles

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestLinesForAnOSAreFoundOutsideCommentsAndChecksOfIt(t *testing.T) {
	const x = "X=/opt/homebrew"
	for _, c := range []struct {
		rel, text string
		want      []int
	}{
		{".zshrc", x + "\n# /opt/homebrew\nX=1 # not /opt/homebrew\n" + x + " # c", []int{1, 4}},
		{".zshrc", "X='# /opt/homebrew'", []int{1}},
		{".zshrc", "cat <<END\n# /opt/homebrew\nEND", []int{2}},
		// The parser can't read it, so only whole comments are known.
		{".zshrc", "if [ $(uname) = Darwin ]; then\n" + x + "\n # /opt/homebrew", []int{2}},
		{".gitconfig", "[a]\n\tb = /Applications ; c\n\t; /Applications\n\tb = c # /Applications\n\tb = \"#/Applications\"", []int{2, 5}},
		{".vimrc", "\" /opt/homebrew\n# /opt/homebrew", []int{1, 2}},
	} {
		if got := linesFor(MacOS, c.rel, c.text); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.text, got, c.want)
		}
	}
	for check, under := range map[string]bool{
		`if [ "$(uname)" = Darwin ]; then @; fi`:                        true,
		"if [ `uname -s` = 'Darwin' ]\nthen\n  true\n  @\nfi":           true,
		`if test "$(uname -s)" = Darwin; then @; fi`:                    true,
		`if [[ $OSTYPE == darwin* ]]; then @; fi`:                       true,
		`if [[ "${OSTYPE}" == "darwin"* ]]; then @; fi`:                 true,
		`if false; then true; elif [[ $OSTYPE = darwin* ]]; then @; fi`: true,
		`[[ $OSTYPE == darwin* ]] && @`:                                 true,
		`[ "$(uname)" = Darwin ] && [ -d /x ] && @`:                     true,
		"[[ $OSTYPE == darwin* ]] && {\n  @\n}":                         true,
		"f() {\n  if [[ $OSTYPE == darwin* ]]; then @; fi\n}":           true,
		"case $(uname) in\n  Linux) true ;;\n  Darwin) @ ;;\nesac":      true,
		"case \"$OSTYPE\" in\n  darwin*) @ ;;\n  *) true ;;\nesac":      true,
		"[[ $OSTYPE == darwin* ]] && cat <<END\n@\nEND":                 true,
		`if [ "$(uname)" = Linux ]; then @; fi`:                         false,
		`if [ "$(uname)" != Linux ]; then @; fi`:                        false,
		`if ! [ "$(uname)" = Darwin ]; then @; fi`:                      false,
		`if [ "$(uname)" = Darwin ]; then true; else @; fi`:             false,
		`if [ "$(uname)" = Darwin ] || true; then @; fi`:                false,
		`if [ "$(uname -m)" = Darwin ]; then @; fi`:                     false,
		`if [[ $OSTYPE == darwin* || -d /x ]]; then @; fi`:              false,
		`if [ -d /opt ]; then @; fi`:                                    false,
		`[ "$(uname)" = Darwin ] || @`:                                  false,
		`[ "$(uname)" = Darwin ] && true || @`:                          false,
		"case $(uname) in\n  Darwin | Linux) @ ;;\nesac":                false,
		"case $(uname) in\n  Linux) true ;&\n  Darwin) @ ;;\nesac":      false,
		"case $OSTYPE in\n  *) @ ;;\nesac":                              false,
	} {
		text := strings.ReplaceAll(check, "@", x)
		if got := len(linesFor(MacOS, ".zshrc", text)) == 0; got != under {
			t.Errorf("%q: under a check: %v", text, got)
		}
	}
	if got := linesFor(Linux, ".profile", "if [ \"$(uname)\" = Linux ]; then\n  X=/home/linuxbrew\nfi"); len(got) > 0 {
		t.Errorf("on a Mac, under a check for Linux: %v", got)
	}
}

func TestLinesAreWrappedWhereTheyAre(t *testing.T) {
	const eval, app = `eval "$(/opt/homebrew/bin/brew shellenv)"`, "export X=/Applications/X.app"
	check := func(body ...string) string {
		return "if [ \"$(uname)\" = Darwin ]; then\n  " + strings.Join(body, "\n  ") + "\nfi"
	}
	for _, c := range []struct {
		name, text, want string
	}{
		{"a run in one block", app + "\nsource /opt/homebrew/a\n. /opt/homebrew/b\n", check(app, "source /opt/homebrew/a", ". /opt/homebrew/b") + "\n"},
		{"split lines", app + "\na=b\n" + app + "\n\n" + app + "\n# c\n" + app, check(app) + "\na=b\n" + check(app) + "\n\n" + check(app) + "\n# c\n" + check(app)},
		{"a command starts a block", "alias b=/opt/homebrew/b\nb /opt/homebrew\n" + app, check("alias b=/opt/homebrew/b") + "\n" + check("b /opt/homebrew", app)},
		{"a command in a substitution", "alias b=/opt/homebrew/b\nexport B=\"/opt/homebrew$(b)\"", check("alias b=/opt/homebrew/b") + "\n" + check("export B=\"/opt/homebrew$(b)\"")},
		{"one in backticks", "alias b=/opt/homebrew/b\nB=/opt/homebrew`b`", check("alias b=/opt/homebrew/b") + "\n" + check("B=/opt/homebrew`b`")},
		{"one by a path", app + "\n" + eval, check(app) + "\n" + check(eval)},
		{"any whole line", "fpath=(/opt/homebrew/f $fpath)\n[ -d /opt/homebrew ] && a=b; " + app + " # c", check("fpath=(/opt/homebrew/f $fpath)", "[ -d /opt/homebrew ] && a=b; "+app+" # c")},
		{"an alias used anywhere", "alias -g B=/opt/homebrew/b\nsource B /opt/homebrew", check("alias -g B=/opt/homebrew/b") + "\n" + check("source B /opt/homebrew")},
		{"a heredoc with nothing in it", "cat >/opt/homebrew/x <<END\nEND", ""},
		{"with an else", "if [ -d /opt/homebrew ]; then P=/opt/homebrew; else P=/usr/local; fi", ""},
		{"with an elif", "if [ -d /opt/homebrew ]; then P=/opt/homebrew; elif [ -d /x ]; then P=/x; fi", ""},
		{"with no else", "if [ -d /opt/homebrew ]; then P=/opt/homebrew; fi", check("if [ -d /opt/homebrew ]; then P=/opt/homebrew; fi")},
		{"with an or", "[[ $OSTYPE == linux* ]] && P=/x || P=/opt/homebrew", ""},
		{"with an or in a test", "[[ -d /opt/homebrew || -d /x ]] && P=1", ""},
		{"with a case", "case $X in a) P=/opt/homebrew ;; *) P=/x ;; esac", ""},
		{"with a loop", "for d in /opt/homebrew /usr/local; do P=$d; done", ""},
		{"with a while", "while false; do P=/opt/homebrew; done", ""},
		{"for both", "export PATH=/home/linuxbrew/.linuxbrew/bin:/opt/homebrew/bin", ""},
		{"for both in a comment", "P=/opt/homebrew # not /home/linuxbrew", check("P=/opt/homebrew # not /home/linuxbrew")},
		{"beside a block", "if true; then\n  a=b\nfi\n" + app, "if true; then\n  a=b\nfi\n" + check(app)},
		{"in a block", "if true; then\n" + app + "\nfi", ""},
		{"ending a block", "if true; then\na=b\nfi; " + app, ""},
		{"in a function", "f() {\n\n" + app + "\n}", ""},
		{"continued", "true &&\n" + app, ""},
		{"in a heredoc", "cat <<END\n" + app + "\nEND", ""},
		{"one that can and one that can't", app + "\nif true; then\n" + app + "\nfi", ""},
	} {
		s, ok := readScript(c.text)
		if !ok {
			t.Fatalf("%s: not read", c.name)
		}
		got, ok := s.wrap(linesFor(MacOS, ".zshrc", c.text), MacOS)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
		if ok && len(linesFor(MacOS, ".zshrc", got)) > 0 {
			t.Errorf("%s: pointed out again:\n%s", c.name, got)
		}
	}
}

func TestLinesOfAGitconfigMoveOnlyWhenEachSettingKeepsItsOrder(t *testing.T) {
	const editor = "[core]\n\teditor = /Applications/E.app/e\n"
	include := func(name string) string { return "[include]\n\tpath = ~/" + name + "\n" }
	for _, c := range []struct {
		name, text, companion string
		want                  bool
	}{
		{"alone", editor, "", true},
		{"after another value", "[core]\n\teditor = vim\n" + editor, "", true},
		{"before another value", editor + "[core]\n\teditor = vim\n", "", false},
		{"before another setting", editor + "[a]\n\teditor = vim\n", "", true},
		{"above the .local file's include", editor + include(".gitconfig.local"), "", true},
		{"below the .local file's include", include(".gitconfig.local") + editor, "", false},
		{"above another include", editor + include(".other"), "", false},
		{"below another include", include(".other") + editor, "", true},
		{"above a conditional include", editor + "[includeIf \"gitdir:~/w/\"]\n\tpath = ~/.w\n", "", false},
		{"above the other OS's companion", editor + include(".gitconfig.linux"), "", true},
		{"above another folder's file of the companion's name", editor + include("work/.gitconfig.macos"), "", false},
		{"below it", include("work/.gitconfig.macos") + editor, "", true},
		{"above its companion", editor + include(".gitconfig.macos"), "[a]\n\tb = c\n", true},
		{"above its companion, which sets it", editor + include(".gitconfig.macos"), "[core]\n\teditor = vim\n", false},
		{"below its companion", include(".gitconfig.macos") + editor, "[a]\n\tb = c\n", true},
		{"below its companion and another value", include(".gitconfig.macos") + "[core]\n\teditor = vim\n" + editor, "", false},
		{"with a companion nothing includes", editor, "[a]\n\tb = c\n", false},
		{"a helper cleared for one URL", "[credential]\n\thelper = osxkeychain\n[credential \"https://github.com\"]\n\thelper =\n\thelper = !/opt/homebrew/bin/gh auth git-credential\n", "", false},
		{"helpers cleared before", "[credential]\n\thelper =\n\thelper = osxkeychain\n", "", true},
		{"a section's header", "[a \"/Applications\"]\n\tb = c\n", "", false},
		{"a continued line", "[a]\n\tb = c \\\n/Applications\n", "", false},
	} {
		repo := t.TempDir()
		source := filepath.Join(repo, "dot_gitconfig")
		componenttest.Write(t, source, c.text)
		if c.companion != "" {
			componenttest.Write(t, source+".macos", c.companion)
		}
		componenttest.Stub(t, "chezmoi", `case $2 in *.macos) exit 1 ;; *) echo "$STUB_SOURCE" ;; esac`)
		t.Setenv("STUB_SOURCE", source)
		tied, ok := readTie(&component.Env{Home: t.TempDir(), Repo: repo}, ".gitconfig", MacOS)
		if ok != c.want {
			t.Errorf("%s: offered: %v", c.name, ok)
		}
		if ok && len(linesFor(MacOS, ".gitconfig", tied.left)) > 0 {
			t.Errorf("%s: left\n%s", c.name, tied.left)
		}
		if ok && !strings.Contains(tied.left, "path = ~/.gitconfig.macos") {
			t.Errorf("%s: the companion is not included:\n%s", c.name, tied.left)
		}
	}
}

func TestACompanionIsIncludedBeforeTheLocalFile(t *testing.T) {
	const mac, local = "[include]\n\tpath = ~/.gitconfig.macos", "[include]\n\tpath = ~/.gitconfig.local"
	for content, want := range map[string]string{
		"":                         mac,
		"[a]\n\tb = c":             "[a]\n\tb = c\n\n" + mac,
		"[a]\n\tb = c\n\n" + local: "[a]\n\tb = c\n\n" + mac + "\n" + local,
		mac + "\n[a]\n\tb = c":     mac + "\n[a]\n\tb = c",
		"[include]\n\tpath = ~/.other\n\tpath = ~/.gitconfig.local": mac + "\n[include]\n\tpath = ~/.other\n\tpath = ~/.gitconfig.local",
	} {
		if got := companionFor(".gitconfig", MacOS).includedBefore(localOf(".gitconfig"), content); got != want {
			t.Errorf("%q:\n%s\nwant\n%s", content, got, want)
		}
	}
}

func TestAGitconfigsOrderIsPerSetting(t *testing.T) {
	got, ok := gitOrder(MacOS, "[a]\n\tb = 1\n[include]\n\tpath = ~/.gitconfig.macos\n\tpath = x\n[a \"s.t\"]\n\tb = 3\n", "[a]\n\tb = 2\n\tc\n")
	want := map[string][]string{"a.b": {"a.b=1", "a.b=2", "include.path=x", "a.b=3"}, "a.c": {"a.c=", "include.path=x"}, "include.path": {"include.path=x"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("%v, %v", got, ok)
	}
	if _, ok := gitOrder(MacOS, "[a\n", ""); ok {
		t.Error("read a broken file")
	}
}
