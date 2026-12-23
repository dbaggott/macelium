package dotfiles

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestAMarkDecidesButNotUnderLibraryOrOverAName(t *testing.T) {
	rules := osRules{companions: true, marks: Marks{{"Library/x", Linux}, {".zshrc.macos", Linux}, {".yabairc", ""}, {".tool", Linux}}}
	for rel, want := range map[string]OS{
		"Library/x": MacOS, ".zshrc.macos": MacOS, ".zshrc.linux": Linux, ".yabairc": "", ".skhdrc": MacOS, ".tool": Linux,
		".tool.macos": "", ".zshrc.local": "", ".gitconfig.linux": Linux,
	} {
		if got := rules.osOf(rel); got != want {
			t.Errorf("%s is for %q, want %q", rel, got, want)
		}
	}
	rules.companions = false
	if got := rules.osOf(".zshrc.linux"); got != "" {
		t.Errorf("below the contract, .zshrc.linux is for %q", got)
	}
}

func TestMarksKeepOnlyWhatTheBuiltInCatalogDoesNotSay(t *testing.T) {
	var m Marks
	for _, step := range []struct {
		rel  string
		os   OS
		want Marks
	}{
		{".tool", MacOS, Marks{{".tool", MacOS}}},
		{".yabairc", "", Marks{{".tool", MacOS}, {".yabairc", ""}}},
		{".tool", Linux, Marks{{".tool", Linux}, {".yabairc", ""}}},
		{".yabairc", MacOS, Marks{{".tool", Linux}}},
		{".yabairc", MacOS, Marks{{".tool", Linux}}},
		{".tool", "", Marks{}},
	} {
		if m = m.With(step.rel, step.os); !slices.Equal(m, step.want) {
			t.Fatalf("%s for %q: %v, want %v", step.rel, step.os, m, step.want)
		}
	}
}

func TestListFilesRaisesTheContractOnlyForWhatNeedsIt(t *testing.T) {
	for _, c := range []struct {
		name, conf, list string
		change           func(*SharedList)
		contract         int
		wantConf         string
		wantLines        string
	}{
		{"nothing", "contract 1\n", "added ~/.a\n", func(*SharedList) {}, 0, "", ""},
		{"a mark", "contract 2\n", "added ~/.a\n", func(l *SharedList) { l.Marks = l.Marks.With(".b", Linux) }, 0, "contract 4\n", "added ~/.a|linux ~/.b"},
		{"a pattern", "contract 1\n", "", func(l *SharedList) { l.Lines = UserList{{Path: ".z/*"}} }, 0, "contract 3\n", "added ~/.z/*"},
		{"a companion", "contract 3\n", "added ~/.a\n", func(*SharedList) {}, OSContract, "contract 4\n", ""},
		// A path's special characters are escaped from contract 3.
		{"a companion, from before patterns", "contract 1\n", "added ~/.a*\n", func(*SharedList) {}, OSContract, "contract 4\n", `added ~/.a\*`},
		{"a mark at contract 4", "contract 4\n", "macos ~/.b\n", func(l *SharedList) { l.Marks = l.Marks.With(".b", "") }, 0, "", ""},
	} {
		repo := t.TempDir()
		componenttest.Write(t, filepath.Join(repo, manifestFile), c.conf)
		componenttest.Write(t, filepath.Join(repo, ListFile), c.list)
		list, err := ReadList(repo)
		if err != nil {
			t.Fatal(err)
		}
		c.change(&list)
		files, err := ListFiles(repo, list, c.contract)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, line := range strings.Split(string(files[ListFile]), "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				got = append(got, line)
			}
		}
		if string(files[manifestFile]) != c.wantConf || strings.Join(got, "|") != c.wantLines {
			t.Errorf("%s: manifest %q, list %q", c.name, files[manifestFile], got)
		}
	}
}

func TestReadListRoundTripsMarksBesideLines(t *testing.T) {
	repo := t.TempDir()
	componenttest.Write(t, filepath.Join(repo, manifestFile), "contract 4\n")
	want := SharedList{Lines: UserList{{Path: ".a"}}, Marks: Marks{{".a", Linux}, {".b c", MacOS}, {".yabairc", ""}}}
	componenttest.Write(t, filepath.Join(repo, ListFile), want.String())
	got, err := ReadList(repo)
	if err != nil || got.String() != want.String() || len(got.Marks) != 3 || len(got.Lines) != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, bad := range []string{"macos ~/.a\nlinux ~/.a\n", "macos .a\n", "windows ~/.a\n"} {
		componenttest.Write(t, filepath.Join(repo, ListFile), bad)
		if _, err := ReadList(repo); err == nil {
			t.Errorf("read %q", bad)
		}
	}
}

func TestACompanionIsLoadedBeforeTheLocalFile(t *testing.T) {
	const mac, local = "[ ! -r ~/.zshrc.macos ] || . ~/.zshrc.macos", "[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local"
	const gitMac, gitLocal = "[include]\n\tpath = ~/.gitconfig.macos", "[include]\n\tpath = ~/.gitconfig.local"
	for _, c := range []struct {
		rel, content, want string
		at                 int
	}{
		{".zshrc", "", mac, 9},
		{".zshrc", "a=b", "a=b\n" + mac, 9},
		{".zshrc", "a=b\n" + local, "a=b\n" + mac + "\n" + local, 9},
		{".zshrc", mac + "\na=b", mac + "\na=b", 9},
		{".zshrc", "a=b\nif [ -r ~/.zshrc.local ]; then\n  source ~/.zshrc.local\nfi", "a=b\n" + mac + "\nif [ -r ~/.zshrc.local ]; then\n  source ~/.zshrc.local\nfi", 9},
		{".zshrc", "a=b\nif [ -r ~/.zshrc.local ]; then\nsource ~/.zshrc.local\nfi", "a=b\n" + mac + "\nif [ -r ~/.zshrc.local ]; then\nsource ~/.zshrc.local\nfi", 9},
		{".zshrc", "a=b\n[ -r ~/.zshrc.local ] &&\nsource ~/.zshrc.local", "a=b\n" + mac + "\n[ -r ~/.zshrc.local ] &&\nsource ~/.zshrc.local", 9},
		{".gitconfig", "[a]\n\tb = c", "[a]\n\tb = c\n\n" + gitMac, 9},
		{".gitconfig", "[a]\n\tb = c\n\n" + gitLocal, "[a]\n\tb = c\n\n" + gitMac + "\n" + gitLocal, 9},
		{".gitconfig", "[include]\n\tpath = ~/.other\n\tpath = ~/.gitconfig.local", gitMac + "\n[include]\n\tpath = ~/.other\n\tpath = ~/.gitconfig.local", 9},
		// Where the lines were, for what comes after them.
		{".zshrc", "a=b\nc=d", "a=b\n" + mac + "\nc=d", 1},
		{".zshrc", local + "\nc=d", mac + "\n" + local + "\nc=d", 1},
	} {
		if got := companionFor(c.rel, MacOS).loadedBefore(localOf(c.rel), c.content, c.at); got != c.want {
			t.Errorf("%q:\n%s\nwant\n%s", c.content, got, c.want)
		}
	}
}

func TestAnEvalStandsAloneOnlyUnindentedAndClosed(t *testing.T) {
	for line, want := range map[string]bool{
		`eval "$(/opt/homebrew/bin/brew shellenv)"`: true, `  eval "$(brew shellenv)"`: false,
		`eval "$(brew`: false, `eval "$(brew shellenv)" &&`: false, `evaluate x`: false,
	} {
		if got := standsAlone(shellSyntax, []string{line}, 1); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}

func TestALineInABlockDoesNotStandAlone(t *testing.T) {
	for content, want := range map[string]bool{
		"if true; then\nX=1\nfi": false, "f() {\n\nX=1\n}": false, "cat <<END\nX=1\nEND": false, "true\nX=1\ntrue": true,
		"for f in ~/z/*(N); do source $f; done\nX=1": true,
	} {
		lines := strings.Split(content, "\n")
		n := slices.Index(lines, "X=1") + 1
		if got := standsAlone(shellSyntax, lines, n); got != want {
			t.Errorf("%q: %v", content, got)
		}
	}
}

func TestAMacIsUsedWithLinuxOnlyOnceSomethingIsForOneOS(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `printf '%s\n' .zshrc $STUB_MANAGED`)
	for _, c := range []struct {
		conf, list, managed string
		this                OS
		want                bool
	}{
		{"contract 4\n", "", "", MacOS, false},
		{"contract 4\n", "", "", Linux, true},
		{"contract 4\n", "linux ~/.a\n", "", MacOS, true},
		{"contract 4\n", "", ".zshrc.linux", MacOS, true},
		{"contract 3\n", "", ".zshrc.linux", MacOS, false},
	} {
		on(t, c.this)
		t.Setenv("STUB_MANAGED", c.managed)
		repo := t.TempDir()
		componenttest.Write(t, filepath.Join(repo, manifestFile), c.conf)
		componenttest.Write(t, filepath.Join(repo, ListFile), c.list)
		if got, err := UsedWithLinux(&component.Env{Repo: repo}); err != nil || got != c.want {
			t.Errorf("%+v: %v, %v", c, got, err)
		}
	}
}
