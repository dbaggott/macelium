package dotfiles

import (
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

func TestOnlyALineThatRunsTheLocalFileLoadsIt(t *testing.T) {
	for line, want := range map[string]bool{
		localOf(".zshrc").loads():                                  true,
		"source ~/.zshrc.local":                                    true,
		`[[ -f "$HOME/.zshrc.local" ]] && . "$HOME/.zshrc.local"`:  true,
		"if [ -f ~/.zshrc.local ]; then source ~/.zshrc.local; fi": true,
		"# source ~/.zshrc.local":                                  false,
		"alias zl='$EDITOR ~/.zshrc.local'":                        false,
		"echo ~/.zshrc.local":                                      false,
		"source ~/.other":                                          false,
	} {
		if got := loadsLocal("a\n"+line+"\nb\n", ".zshrc.local"); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}

// An error of chezmoi's must not pass a shared file off as this machine's own,
// which macelium edits.
func TestAStartupFileIsUnsharedOnlyWhenChezmoiSaysSo(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home}
	componenttest.Write(t, filepath.Join(home, ".zshrc"), "mine\n")
	for stub, fails := range map[string]bool{
		`[ "$1" = managed ]`:                               false,
		`echo "bad config" >&2; exit 1`:                    true,
		`[ "$1" = managed ] && echo "` + home + `/.zshrc"`: true,
	} {
		componenttest.Stub(t, "chezmoi", stub)
		if s, err := ReadStartup(env, ".zshrc"); (err != nil) != fails || s.Shared {
			t.Errorf("%s: %+v, %v", stub, s, err)
		}
	}
}

// One macelium created counts as not there, and one that was synced so doesn't.
func TestAFileThatOnlyLoadsItsLocalFileCountsAsNotThereUnlessSynced(t *testing.T) {
	SetLoadersAreAbsent(true)
	t.Cleanup(func() { SetLoadersAreAbsent(false) })
	home := t.TempDir()
	env := &component.Env{Home: home}
	target := filepath.Join(home, ".zshrc")
	componenttest.Write(t, target, localOf(".zshrc").loads()+"\n")
	hash, ok := syncrecord.Hash(target)
	if !ok {
		t.Fatal("no hash")
	}
	record := syncrecord.Read(filepath.Join(home, "state"))
	inv := Files{Record: record}
	if f := inv.differing(env, ".zshrc", 'M'); f.Status != " A" || f.Unwritten {
		t.Errorf("created: %+v", f)
	}
	record.Set(target, syncrecord.Entry{Hash: "644:" + syncrecord.Of([]byte("before\n"))})
	if f := inv.differing(env, ".zshrc", 'M'); f.Status != "DA" {
		t.Errorf("created in place of one deleted: %+v", f)
	}
	record.Set(target, syncrecord.Entry{Hash: hash})
	if f := inv.differing(env, ".zshrc", 'M'); f.Status != " M" {
		t.Errorf("synced: %+v", f)
	}
}
