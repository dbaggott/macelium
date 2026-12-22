package dotfiles

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// parts returns m's parts as text: a clean part as it is, and a conflict as
// [mac|repo].
func parts(m Merging) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Conflict {
			b.WriteString("[" + string(p.Mac) + "|" + string(p.Repo) + "]")
		} else {
			b.WriteString(string(p.Text))
		}
	}
	return b.String()
}

// With a base, edits that combine are merged and the rest are conflicts.
func TestStartMergeMergesWhatCombinesAndKeepsEachConflict(t *testing.T) {
	c, env, item := mergeSetup(t, "one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n", "one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\nnine\n")
	m, err := c.StartMerge(env, item)
	if err != nil || m.Conflicts() != 0 || string(m.Result(nil)) != "one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\nnine\n" {
		t.Errorf("clean: %q, %v", parts(m), err)
	}
	c, env, item = mergeSetup(t, "one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n", "one\ntheirs\nthree\nfour\nfive\nsix\nSEVEN\neight\n")
	m, err = c.StartMerge(env, item)
	if want := "one\n[mine\n|theirs\n]three\nfour\nfive\nsix\nSEVEN\neight\n"; err != nil || parts(m) != want {
		t.Errorf("overlap: %q, %v; want %q", parts(m), err, want)
	}
	if got := string(m.Result([][]byte{[]byte("both\n")})); got != "one\nboth\nthree\nfour\nfive\nsix\nSEVEN\neight\n" {
		t.Errorf("resolved: %q", got)
	}
}

// The user's merge.conflictStyle changes no conflict's lines, outside a
// repository, where git merge-file reads it over any -c, too.
func TestStartMergeKeepsTheBaseOutOfEachSideWhateverTheConflictStyle(t *testing.T) {
	for _, style := range []string{"diff3", "zdiff3", "merge"} {
		c, env, item := mergeSetup(t, "one\nmine\nthree\n", "one\ntheirs\nthree\n")
		config := t.TempDir() + "/gitconfig"
		componenttest.Write(t, config, "[merge]\n\tconflictStyle = "+style+"\n")
		t.Setenv("GIT_CONFIG_GLOBAL", config)
		t.Chdir(t.TempDir())
		m, err := c.StartMerge(env, item)
		if want := "one\n[mine\n|theirs\n]three\n"; err != nil || parts(m) != want {
			t.Errorf("%s: %q, %v; want %q", style, parts(m), err, want)
		}
	}
}

// A conflict git marks in a form not read in full, as in a file with CRLF line
// endings, makes the file one that can't be merged, not one with no conflict.
func TestStartMergeRefusesConflictsItCannotRead(t *testing.T) {
	const base = "one\r\ntwo\r\nthree\r\n"
	c, env, item := mergeSetup(t, "one\r\nmine\r\nthree\r\n", "")
	commit(t, env.Repo, "dot_plain", base)
	c.record.Set(item.Target, syncrecord.Entry{Commit: headOf(t, env.Repo), Hash: "644:" + hashOf([]byte(base))})
	componenttest.Write(t, item.Source, "one\r\ntheirs\r\nthree\r\n")
	if m, err := c.StartMerge(env, item); err == nil {
		t.Errorf("merged %q", parts(m))
	}
}

// Lines that look like git's conflict markers are a file's own lines.
func TestStartMergeReadsAFilesOwnMarkerLinesAsLines(t *testing.T) {
	const marks = "<<<<<<< mac\n=======\n>>>>>>> repo\n"
	const rest = marks + "four\nfive\nsix\nseven\neight\n"
	c, env, item := mergeSetup(t, "one\nmine\n"+rest, "")
	commit(t, env.Repo, "dot_plain", "one\ntwo\n"+rest)
	c.record.Set(item.Target, syncrecord.Entry{Commit: headOf(t, env.Repo), Hash: "644:" + hashOf([]byte("one\ntwo\n"+rest))})
	componenttest.Write(t, item.Source, "one\ntheirs\n"+rest)
	m, err := c.StartMerge(env, item)
	if want := "one\n[mine\n|theirs\n]" + marks + "four\nfive\nsix\nseven\neight\n"; err != nil || parts(m) != want {
		t.Errorf("got %q, %v; want %q", parts(m), err, want)
	}
}

// Without a base, each difference is a conflict of its own, however near the
// next; a file never synced has none.
func TestStartMergeWithNoBaseMakesEachDifferenceAConflict(t *testing.T) {
	const want = "one\n[mine\n|theirs\n]three\n[|added\n]four\nfive\nsix\nseven\n[eight\n|]"
	mac, repo := "one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n", "one\ntheirs\nthree\nadded\nfour\nfive\nsix\nseven\n"
	c, env, item := mergeSetup(t, mac, repo)
	c.record.Set(item.Target, syncrecord.Entry{Commit: headOf(t, env.Repo), Hash: "644:0000"})
	m, err := c.StartMerge(env, item)
	if err != nil || parts(m) != want || m.Conflicts() != 3 {
		t.Errorf("no base: %q, %v; want %q", parts(m), err, want)
	}
	c, env, item = mergeSetup(t, mac, repo)
	c.unwritten[item.Target] = true
	if m, err = c.StartMerge(env, item); err != nil || parts(m) != want {
		t.Errorf("never synced: %q, %v; want %q", parts(m), err, want)
	}
	if got := string(m.Result([][]byte{[]byte("theirs\n"), nil, []byte("eight\n")})); got != "one\ntheirs\nthree\nfour\nfive\nsix\nseven\neight\n" {
		t.Errorf("resolved: %q", got)
	}
}

// A file git can't merge as text can't be merged, with a base or without.
func TestStartMergeRefusesABinaryFile(t *testing.T) {
	c, env, item := mergeSetup(t, "a\x00c\n", "a\x00d\n")
	if _, err := c.StartMerge(env, item); err == nil {
		t.Error("with a base: merged")
	}
	c.unwritten[item.Target] = true
	if _, err := c.StartMerge(env, item); err == nil {
		t.Error("with no base: merged")
	}
}

// A file edited on both sides can be merged whether or not its edits
// overlap, and counts its conflicts; a binary one can't.
func TestCompareSidesOffersAMergeOfTextAlone(t *testing.T) {
	for _, tt := range []struct {
		name, mac, repo string
		merges          bool
		conflicts       int
	}{
		{"clean", "one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n", "one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n", true, 0},
		{"overlap", "one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n", "one\ntheirs\nthree\nfour\nfive\nsix\nseven\neight\n", true, 1},
		{"binary", "a\x00c\n", "a\x00d\n", false, 0},
	} {
		c, env, item := mergeSetup(t, tt.mac, tt.repo)
		if got := c.compareSides(env, item); got != tt.merges {
			t.Errorf("%s: merges %v", tt.name, got)
		}
		sides, ok := c.Sides(item.Target)
		if !ok || !sides.Based || sides.Conflicts != tt.conflicts || sides.Overlap != (tt.conflicts > 0) || sides.Merges != (tt.merges && tt.conflicts == 0) {
			t.Errorf("%s: sides %+v, %v", tt.name, sides, ok)
		}
	}
	c, env, item := mergeSetup(t, "mine\n", "theirs\n")
	c.unwritten[item.Target] = true
	if !c.compareSides(env, item) {
		t.Error("never synced: no merge")
	}
	if sides, _ := c.Sides(item.Target); sides.Based || sides.Conflicts != 1 {
		t.Errorf("never synced: %+v", sides)
	}
}

// A merge goes to the state repo as a share of the merged result does, and
// is left out, as failed, when either side changed since it was shown.
func TestWritePlainWritesAMergeAsItWasShown(t *testing.T) {
	for name, change := range map[string]func(target, source string){
		"unchanged":    func(string, string) {},
		"this machine": func(target, _ string) { componenttest.Write(t, target, "shared\nmine\nlater\n") },
		"the repo":     func(_, source string) { componenttest.Write(t, source, "shared\ntheirs\nlater\n") },
	} {
		t.Run(name, func(t *testing.T) {
			env, _ := stateRepo(t, "")
			source := env.Repo + "/home/dot_config/app/plain"
			componenttest.Write(t, source, "shared\ntheirs\n")
			target := env.Home + "/.config/app/plain"
			componenttest.Write(t, target, "shared\nmine\n")
			c := New().(*Component)
			c.snapshot = map[string]string{target: stateOf(target)}
			c.sourceShown = map[string]string{target: stateOf(source)}
			change(target, source)
			root := t.TempDir()
			componenttest.Write(t, root+"/home/dot_config/app/plain", "shared\ntheirs\n")
			item := component.Item{Key: "dotfile:~/.config/app/plain", Source: source, Target: target}
			d := component.Decision{Item: item, Outcome: reconcile.Merge, Merged: []byte("shared\nmine\ntheirs\n")}

			refused, err := c.writePlain(editWriter{root: root}, env, []component.Decision{d})
			if err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(root + "/home/dot_config/app/plain")
			if name == "unchanged" {
				if len(refused) != 0 || string(got) != "shared\nmine\ntheirs\n" {
					t.Errorf("refused %+v, wrote %q", refused, got)
				}
				return
			}
			if len(refused) != 1 || refused[0].Left != component.LeftFailed || string(got) != "shared\ntheirs\n" {
				t.Errorf("refused %+v, wrote %q", refused, got)
			}
		})
	}
}

// A merge's confirmed secret-looking lines are accepted by their numbers in
// the merged result, with the result's lines shown.
func TestWritePlainAcceptsAMergesOwnSecretLines(t *testing.T) {
	env, _ := stateRepo(t, "")
	source := env.Repo + "/home/dot_plain"
	componenttest.Write(t, source, "theirs\n")
	target := env.Home + "/.plain"
	componenttest.Write(t, target, "mine\n")
	c := New().(*Component)
	c.snapshot = map[string]string{target: stateOf(target)}
	c.sourceShown = map[string]string{target: stateOf(source)}
	c.edits = map[string][]int{target: {9}}
	item := component.Item{Key: "dotfile:~/.plain", Source: source, Target: target, Secrets: []string{"export T=…"}}
	d := component.Decision{Item: item, Outcome: reconcile.Merge, Merged: []byte("theirs\nexport T=x\n"), MergedSecrets: []int{2}, WithSecrets: true}
	w := &accepter{editWriter: editWriter{root: t.TempDir()}}
	componenttest.Write(t, w.root+"/home/dot_plain", "theirs\n")
	if refused, err := c.writePlain(w, env, []component.Decision{d}); err != nil || len(refused) != 0 {
		t.Fatalf("refused %+v, %v", refused, err)
	}
	if want := []any{"home/dot_plain", []int{2}, []string{"~/.plain: export T=…"}}; !reflect.DeepEqual(w.accepted, want) {
		t.Errorf("accepted %v, want %v", w.accepted, want)
	}
}

// accepter records what it is told to accept.
type accepter struct {
	editWriter
	accepted []any
}

func (a *accepter) Accept(path string, numbers []int, shown []string) {
	a.accepted = []any{path, numbers, shown}
}
