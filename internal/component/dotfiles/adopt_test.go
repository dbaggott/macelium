package dotfiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// lateSaver answers no to each question, after running save, as an operator
// does whose $EDITOR returned before they saved.
type lateSaver struct {
	componenttest.Executor
	save func()
}

func (x *lateSaver) Confirm(string, bool) bool {
	x.save()
	return false
}

func (x *lateSaver) Ask(string, bool, func()) (bool, bool) { return false, false }
func (x *lateSaver) Value(string, string) (string, bool)   { return "", false }
func (x *lateSaver) Choose(string, []string) (int, bool)   { return 0, false }

// A source saved after the editor returned is not the change set's to
// revert, so the refusal does not say the edit was undone.
func TestADeclinedEditSavedAfterTheEditorReturnedIsLeftAndNotCalledUndone(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	source := filepath.Join(root, "greeting.tmpl")
	componenttest.Write(t, source, "shared\n")
	for _, args := range [][]string{
		{"init", "-q"}, {"add", "--all"},
		{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "state"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
	}
	componenttest.Stub(t, "chezmoi", `echo "MM greeting"`)
	t.Setenv("VISUAL", "true")
	x := &lateSaver{save: func() { componenttest.Write(t, source, "edited\n") }}
	cs, err := staterepo.Open(x, root, []string{"greeting.tmpl"})
	if err != nil {
		t.Fatal(err)
	}
	env := &component.Env{Repo: root, Home: home}
	item := component.Item{Key: "dotfile:~/greeting", Source: source}

	refused, err := editSource(x, cs, env, item)
	if err != nil || len(refused) != 1 {
		t.Fatalf("refused %+v, %v", refused, err)
	}
	if want := filepath.Join(home, "greeting") + " still differs from its edited source"; refused[0].Why != want {
		t.Errorf("why %q, want %q", refused[0].Why, want)
	}
	if got, _ := os.ReadFile(source); string(got) != "edited\n" {
		t.Errorf("the source %q", got)
	}
	if got := cs.Paths(); len(got) != 0 {
		t.Errorf("paths %q", got)
	}
}
