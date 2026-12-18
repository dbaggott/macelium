package dotfiles

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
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

	refused, err := editSource(x, cs, env, item, nil)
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

// A plain file is shared only as it was shown: one whose contents or mode
// changed since then is left out, as a failure, with nothing written.
func TestWritePlainSharesAFileOnlyAsItWasShown(t *testing.T) {
	for name, change := range map[string]func(target string) error{
		"unchanged":  func(string) error { return nil },
		"contents":   func(target string) error { return os.WriteFile(target, []byte("shared\nmine\nlater\n"), 0o644) },
		"mode":       func(target string) error { return os.Chmod(target, 0o755) },
		"unreadable": func(target string) error { return os.Chmod(target, 0o000) },
		"removed":    os.Remove,
		"folder": func(target string) error {
			return errors.Join(os.Remove(target), os.Mkdir(target, 0o755))
		},
		"symlink to it as shown": func(target string) error {
			moved := filepath.Dir(target) + "/moved"
			return errors.Join(os.Rename(target, moved), os.Symlink(moved, target))
		},
		"pipe": func(target string) error { return errors.Join(os.Remove(target), syscall.Mkfifo(target, 0o644)) },
	} {
		t.Run(name, func(t *testing.T) {
			env, _ := stateRepo(t, "")
			source := env.Repo + "/home/dot_config/app/plain"
			componenttest.Write(t, source, "shared\n")
			target := env.Home + "/.config/app/plain"
			componenttest.Write(t, target, "shared\nmine\n")
			c := New().(*Component)
			c.snapshot = map[string]string{target: stateOf(target)}
			if err := change(target); err != nil {
				t.Fatal(err)
			}
			// The writer's root is a copy of the checkout.
			root := t.TempDir()
			componenttest.Write(t, root+"/home/dot_config/app/plain", "shared\n")
			item := component.Item{Key: "dotfile:~/.config/app/plain", Source: source, Target: target}

			refused, err := c.writePlain(editWriter{root: root}, env, []component.Decision{{Item: item}})
			if err != nil {
				t.Fatal(err)
			}
			copied, _ := os.ReadFile(root + "/home/dot_config/app/plain")
			files, _ := filepath.Glob(root + "/home/dot_config/app/*")
			t.Cleanup(func() { _ = os.Chmod(target, 0o644) })
			if name == "unchanged" {
				if got, err := os.ReadFile(root + "/home/dot_config/app/plain"); len(refused) != 0 || err != nil || string(got) != "shared\nmine\n" {
					t.Errorf("refused %+v, wrote %q, %v", refused, got, err)
				}
				return
			}
			want := []component.Refusal{{Item: item, Why: editedSince, Left: component.LeftFailed}}
			if !reflect.DeepEqual(refused, want) || string(copied) != "shared\n" || len(files) != 1 {
				t.Errorf("refused %+v, left %q in %q; want %+v and nothing written", refused, copied, files, want)
			}
		})
	}
}
