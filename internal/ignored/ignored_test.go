package ignored

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/machine"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect a Mac's wording, whatever they run on.
func init() { wording.SetMachine("Mac") }

func TestAddAndRemove(t *testing.T) {
	home := t.TempDir()
	one, two := App("one", "One App"), App("two", "Two\tnames\n")
	if wrote, err := Add(history.New(t.TempDir(), t.TempDir()), home, nil); wrote || err != nil {
		t.Errorf("adding nothing: %v, %v", wrote, err)
	}
	if wrote, err := Add(history.New(t.TempDir(), t.TempDir()), home, []component.Ignored{one, two, one}); !wrote || err != nil {
		t.Fatalf("adding: %v, %v", wrote, err)
	}
	if wrote, err := Add(history.New(t.TempDir(), t.TempDir()), home, []component.Ignored{one}); wrote || err != nil {
		t.Errorf("adding again: %v, %v", wrote, err)
	}
	data, _ := os.ReadFile(File(home))
	if want := "app:one\tOne App\napp:two\tTwo names \n"; string(data) != want {
		t.Errorf("record %q, want %q", data, want)
	}
	if err := Remove(history.New(t.TempDir(), t.TempDir()), home, []string{one.Key}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(home)
	if want := []component.Ignored{{Key: two.Key, Name: "Two names "}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("read %v, %v, want %v", got, err, want)
	}
}

func TestLabelsOfLinesWithAndWithoutAName(t *testing.T) {
	home := t.TempDir()
	text := "\napp:com.example.one\napp:com.example.two\tTwo\nbrew:wget\ncask:iterm2\ntap:me/tap\nmas:Example App\nvscode:me.ext\n" +
		"macos:com.apple.dock:autohide\nmacos:touch_id_sudo\nmacos:d:k\tsetting d k (mine)\n"
	if err := component.WriteLocalFile(history.New(t.TempDir(), t.TempDir()), "ignored-list", history.Asked, File(home), text); err != nil {
		t.Fatal(err)
	}
	items, err := Read(home)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range items {
		got = append(got, Label(item))
	}
	want := []string{
		"app com.example.one", "app Two", "formula wget", "cask iterm2", "tap me/tap", "App Store app Example App", "VS Code extension me.ext",
		"setting com.apple.dock autohide", "Touch ID for sudo", "setting d k (mine)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestALineOfAnUnknownKindIsAnError(t *testing.T) {
	for _, line := range []string{"npm:x\tx", "wget", "brew:", "brew \"wget\"", "macos:autohide", "# mine"} {
		home := t.TempDir()
		if err := component.WriteLocalFile(history.New(t.TempDir(), t.TempDir()), "ignored-list", history.Asked, File(home), "brew:hello\n"+line+"\n"); err != nil {
			t.Fatal(err)
		}
		_, err := Read(home)
		if err == nil || !strings.HasPrefix(err.Error(), "couldn't read what this Mac ignores: ") || !strings.HasSuffix(err.Error(), ":2: not an item macelium can ignore: "+line) {
			t.Errorf("%s: %v", line, err)
		}
		if err := Remove(history.New(t.TempDir(), t.TempDir()), home, []string{"brew:hello"}); err == nil {
			t.Errorf("%s: rewrote a record it can't read", line)
		}
	}
}

func TestAFolderRaisesTheContractAndReadsBack(t *testing.T) {
	home := t.TempDir()
	if _, err := Add(history.New(t.TempDir(), t.TempDir()), home, []component.Ignored{Pattern(".zsh/**")}); err != nil {
		t.Fatal(err)
	}
	if got, err := machine.ReadContract(home); err != nil || got != PatternContract {
		t.Fatalf("contract %d, %v after a pattern", got, err)
	}
	if _, err := Add(history.New(t.TempDir(), t.TempDir()), home, []component.Ignored{Folder(".config/nvim")}); err != nil {
		t.Fatal(err)
	}
	if got, err := machine.ReadContract(home); err != nil || got != FolderContract {
		t.Errorf("contract %d, %v after a folder", got, err)
	}
	items, err := Read(home)
	if err != nil || len(items) != 2 || Label(items[1]) != "folder ~/.config/nvim" {
		t.Fatalf("read %v, %v", items, err)
	}
	if rel, ok := FolderOf(items[1]); !ok || rel != ".config/nvim" {
		t.Errorf("FolderOf: %q, %v", rel, ok)
	}
	// As written by hand.
	if item, ok := parse("folder:~/.config/nvim/"); !ok || item != Folder(".config/nvim") {
		t.Errorf("parse: %v, %v", item, ok)
	}
}
