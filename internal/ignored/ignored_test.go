package ignored

import (
	"os"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
)

func TestAddAndRemove(t *testing.T) {
	home := t.TempDir()
	one, two := component.Ignored{Key: "app:one", Name: "One App"}, component.Ignored{Key: "macos:com.example:a key", Name: "Two\tnames\n"}
	if wrote, err := Add(home, nil); wrote || err != nil {
		t.Errorf("adding nothing: %v, %v", wrote, err)
	}
	if wrote, err := Add(home, []component.Ignored{one, two, one}); !wrote || err != nil {
		t.Fatalf("adding: %v, %v", wrote, err)
	}
	if wrote, err := Add(home, []component.Ignored{one}); wrote || err != nil {
		t.Errorf("adding again: %v, %v", wrote, err)
	}
	data, _ := os.ReadFile(File(home))
	if want := "app:one\tOne App\nmacos:com.example:a key\tTwo names \n"; string(data) != want {
		t.Errorf("record %q, want %q", data, want)
	}
	if err := Remove(home, []string{one.Key}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(home)
	if want := []component.Ignored{{Key: two.Key, Name: "Two names "}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("read %v, %v, want %v", got, err, want)
	}
}

// A line with no name, as one written by hand may be, goes by its key.
func TestReadNamesALineWithNoNameByItsKey(t *testing.T) {
	home := t.TempDir()
	if err := component.WriteOverlay(File(home), "\napp:one\n"); err != nil {
		t.Fatal(err)
	}
	got, err := Read(home)
	if want := []component.Ignored{{Key: "app:one", Name: "app:one"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("read %v, %v, want %v", got, err, want)
	}
}
