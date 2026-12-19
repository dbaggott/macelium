package brew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

func TestAddGoesAfterTheLastEntryOfItsKindKeepingComments(t *testing.T) {
	b := parseBrewfile("# taps\ntap \"a/b\"\n\n# tools\nbrew \"jq\" # json\nbrew \"tree\"\n\ncask \"chrome\"\n")
	b.add("brew", `brew "wget"`)
	b.add("tap", `tap "c/d"`)
	b.add("mas", `mas "x"`)
	want := "# taps\ntap \"a/b\"\ntap \"c/d\"\n\n# tools\nbrew \"jq\" # json\nbrew \"tree\"\nbrew \"wget\"\n\ncask \"chrome\"\nmas \"x\"\n"
	if got := b.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAddSkipsAnEntryInsideABlock(t *testing.T) {
	b := parseBrewfile("brew \"jq\"\nif OS.mac?\n  brew \"mac\"\nend\n")
	b.add("brew", `brew "wget"`)
	if want := "brew \"jq\"\nbrew \"wget\"\nif OS.mac?\n  brew \"mac\"\nend\n"; b.String() != want {
		t.Errorf("got %q", b.String())
	}
}

func TestRemoveDeletesOnlyTheEntrysLine(t *testing.T) {
	b := parseBrewfile("brew \"jq\" # json\n# keep\nbrew 'wget', args: [\"x\"]\nbrew \"tree\"\n")
	if why := b.remove("brew", "wget"); why != "" {
		t.Fatal(why)
	}
	if want := "brew \"jq\" # json\n# keep\nbrew \"tree\"\n"; b.String() != want {
		t.Errorf("got %q", b.String())
	}
}

func TestRemoveRefusesABlockOrAnEntrySpanningLines(t *testing.T) {
	for text, want := range map[string]string{
		"if OS.mac?\n  brew \"wget\"\nend\n":        "its line 2 is inside a Ruby block",
		"%w[a].each do |x|\n  brew \"wget\"\nend\n": "its line 2 is inside a Ruby block",
		"brew \"wget\",\n  args: [\"x\"]\n":         "its line 1 does not hold the whole entry",
		"brew \"wget\" do\n  x\nend\n":              "its line 1 does not hold the whole entry",
		"brew \"jq\"\n":                             `no line of it names brew "wget"`,
	} {
		b := parseBrewfile(text)
		if why := b.remove("brew", "wget"); why != want {
			t.Errorf("%q: why %q, want %q", text, why, want)
		}
		if b.String() != text {
			t.Errorf("%q changed: %q", text, b.String())
		}
	}
}

func TestABlockClosesForWhatFollows(t *testing.T) {
	for _, text := range []string{
		"if OS.mac?\n  brew \"mac\"\nend\nbrew \"wget\"\n",
		"%w[a].each { |x|\n  brew x\n}\nbrew \"wget\"\n",
		"if OS.mac? then brew \"mac\" end\nbrew \"wget\"\n",
		"if OS.mac?\n  endpoint = 1\nend\nbrew \"wget\"\n",
	} {
		b := parseBrewfile(text)
		if why := b.remove("brew", "wget"); why != "" {
			t.Errorf("%q: %s", text, why)
		}
	}
}

func TestABraceBlockIsABlock(t *testing.T) {
	b := parseBrewfile("%w[a].each { |x|\n  brew \"wget\"\n}\n")
	if why := b.remove("brew", "wget"); why != "its line 2 is inside a Ruby block" {
		t.Errorf("why %q", why)
	}
}

func TestLeaveEntryNamesAnyKindOfEntry(t *testing.T) {
	for key, want := range map[string]entryRef{
		"brew:service:postgresql":                {"brew", "postgresql"},
		"brew:vscode-extension:ms-python.python": {"vscode", "ms-python.python"},
		"brew:app:Xcode":                         {"mas", "Xcode"},
	} {
		if word, name, ok := leaveEntry(component.Item{Key: key}); !ok || (entryRef{word, name}) != want {
			t.Errorf("%s: %s %s %v", key, word, name, ok)
		}
	}
}

func TestEntryLinesAddATapItLacksAndTrustAThirdPartyFormula(t *testing.T) {
	have := parseBrewfile("tap \"a/b\"\n")
	for _, c := range []struct {
		word, name string
		want       [][2]string
	}{
		{"brew", "jq", [][2]string{{"brew", `brew "jq"`}}},
		{"brew", "a/b/x", [][2]string{{"brew", `brew "a/b/x", trusted: true`}}},
		{"brew", "c/d/x", [][2]string{{"tap", `tap "c/d"`}, {"brew", `brew "c/d/x", trusted: true`}}},
		{"cask", "c/d/y", [][2]string{{"tap", `tap "c/d"`}, {"cask", `cask "c/d/y"`}}},
		{"tap", "e/f", [][2]string{{"tap", `tap "e/f"`}}},
	} {
		got := entryLines(nil, nil, "", c.word, c.name, have)
		if len(got) != len(c.want) {
			t.Errorf("%s %s: %v", c.word, c.name, got)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s %s: %v, want %v", c.word, c.name, got, c.want)
			}
		}
	}
}

// writer records the paths an in-process writer changed under its root.
type writer struct {
	root  string
	paths []string
}

func (w *writer) Edit(write func(string) ([]string, error)) error {
	paths, err := write(w.root)
	w.paths = append(w.paths, paths...)
	return err
}

func (w *writer) Run(write func(string) error) (func() ([]string, error), error) {
	return func() ([]string, error) { return nil, nil }, write(w.root)
}

func (*writer) Revert(...string) ([]string, error) { return nil, nil }

func (*writer) OnDiscard(func() error)         {}
func (*writer) Accept(string, []int, []string) {}

func TestAdoptWritesUnderTheChangeSetsRoot(t *testing.T) {
	checkout, root := t.TempDir(), t.TempDir()
	env := &component.Env{Home: t.TempDir(), Repo: checkout, Brewfile: filepath.Join(checkout, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"jq\"\n")
	componenttest.Write(t, filepath.Join(root, "Brewfile"), "brew \"jq\"\nbrew \"wget\"\n")
	c := New().(*Component)
	w := &writer{root: root}
	refused, err := c.Adopt(nil, w, env, []component.Decision{
		{Item: component.Item{Kind: component.Unlisted, Key: "brew:cask:firefox"}, Outcome: reconcile.Share},
		componenttest.Decided(reconcile.Remove, component.Item{Kind: component.Missing, Key: "brew:formula:wget"}, nil, &component.Entry{}),
		componenttest.Decided(reconcile.Remove, component.Item{Kind: component.Missing, Key: "brew:formula:absent"}, nil, &component.Entry{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(refused) != 1 || refused[0].Item.Key != "brew:formula:absent" || refused[0].Path != "Brewfile" {
		t.Errorf("refused %+v", refused)
	}
	data, _ := os.ReadFile(filepath.Join(root, "Brewfile"))
	if string(data) != "brew \"jq\"\ncask \"firefox\"\n" {
		t.Errorf("root's Brewfile %q", data)
	}
	if data, _ := os.ReadFile(env.Brewfile); string(data) != "brew \"jq\"\n" {
		t.Errorf("the checkout's Brewfile changed: %q", data)
	}
	if strings.Join(w.paths, ",") != "Brewfile" {
		t.Errorf("paths %v", w.paths)
	}
	if got := c.Touches(env, []component.Decision{{}}); len(got) != 1 || got[0] != "Brewfile" {
		t.Errorf("touches %v", got)
	}
}

func TestEachBrewfilesOwnNameOfAnEntryIsEdited(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"jq\"\nbrew \"python\"\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"python@3.13\"\nbrew \"tree\"\n")
	c := New().(*Component)
	c.spellings = map[string][]entryRef{"": {{"brew", "python"}, {"brew", "python@3.13"}}}
	for _, name := range []string{"python", "python@3.13"} {
		d := []component.Decision{componenttest.Decided(reconcile.Remove, component.Item{Key: "brew:formula:" + name}, componenttest.LocalEntry(), &component.Entry{})}
		root := t.TempDir()
		componenttest.Write(t, filepath.Join(root, "Brewfile"), "brew \"jq\"\nbrew \"python\"\n")
		if refused, err := c.Adopt(nil, &writer{root: root}, env, d); err != nil || len(refused) > 0 {
			t.Errorf("%s: refused %+v, %v", name, refused, err)
		}
		componenttest.Write(t, LocalBrewfile(home), "brew \"python@3.13\"\nbrew \"tree\"\n")
		if _, refused, err := c.Record(&componenttest.Executor{}, env, d); err != nil || len(refused) > 0 {
			t.Errorf("%s: refused %+v, %v", name, refused, err)
		}
		shared, _ := os.ReadFile(filepath.Join(root, "Brewfile"))
		local, _ := os.ReadFile(LocalBrewfile(home))
		if string(shared) != "brew \"jq\"\n" || string(local) != "brew \"tree\"\n" {
			t.Errorf("%s: Brewfile %q, Brewfile.local %q", name, shared, local)
		}
	}
}

// Removing an entry's line is refused when the Brewfile would still list it,
// and then none of its lines is removed, while another entry is still added.
func TestAdoptRefusesARemovalThatLeavesTheEntryListed(t *testing.T) {
	for brewfile, refuses := range map[string]bool{
		"brew \"jq\"\nbrew \"wget\"\n":                           false,
		"brew \"wget\"\nbrew \"wget\", args: [\"x\"]\n":          true,
		"brew \"wget\"\n%w[wget].each { |f| brew f }\n":          true,
		"brew \"wget\"\ninstance_eval File.read(\"extra.rb\")\n": true,
		"brew \"wget\"\ncask \"wget\"\n":                         false,
		"brew \"wget\" # wget, again\nbrew \"jq\" # not wget\n":  false,
	} {
		root := t.TempDir()
		env := &component.Env{Home: t.TempDir(), Repo: root, Brewfile: filepath.Join(root, "Brewfile")}
		componenttest.Write(t, env.Brewfile, brewfile)
		refused, err := New().(*Component).Adopt(nil, &writer{root: root}, env, []component.Decision{
			componenttest.Decided(reconcile.Remove, component.Item{Kind: component.Missing, Key: "brew:formula:wget"}, nil, &component.Entry{}),
			{Item: component.Item{Kind: component.Unlisted, Key: "brew:cask:firefox"}, Outcome: reconcile.Share},
		})
		if err != nil || (len(refused) == 1) != refuses {
			t.Errorf("%q: refused %+v, %v", brewfile, refused, err)
		}
		if data, _ := os.ReadFile(env.Brewfile); refuses && string(data) != brewfile+"cask \"firefox\"\n" {
			t.Errorf("%q: the Brewfile written %q", brewfile, data)
		}
	}
}
