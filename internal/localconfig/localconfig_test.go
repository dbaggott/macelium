package localconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/history"
)

// settings is one setting, color, whose values are red and blue in either
// case, shown in upper case.
var settings = []Setting{{
	Key: "color", Default: "RED",
	Check: func(v string) (string, error) {
		if !strings.EqualFold(v, "red") && !strings.EqualFold(v, "blue") {
			return "", errors.New("red or blue")
		}
		return strings.ToUpper(v), nil
	},
}}

func read(t *testing.T, content string) (*File, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := Read(path, settings)
	if err != nil {
		t.Fatal(err)
	}
	return f, path
}

func get(f *File) string {
	v, fromFile := f.Get("color")
	if fromFile {
		return v + " (file)"
	}
	return v + " (default)"
}

func problems(f *File) []string {
	var p []string
	for _, b := range f.Bad {
		p = append(p, fmt.Sprintf("%d: %s: %s", b.Number, b.Text, b.Problem))
	}
	return p
}

func TestAMissingFileSetsNothing(t *testing.T) {
	f, _ := read(t, "")
	if get(f) != "RED (default)" || len(f.Bad) > 0 {
		t.Errorf("got %s, %v", get(f), f.Bad)
	}
}

func TestReadTakesKeyValueLinesCommentsAndBlankLines(t *testing.T) {
	f, _ := read(t, "# mine\n\n  color   blue  \n")
	if get(f) != "BLUE (file)" || len(f.Bad) > 0 {
		t.Errorf("got %s, %v", get(f), f.Bad)
	}
}

func TestEachBadLineIsReportedAndTheGoodLinesStillApply(t *testing.T) {
	f, _ := read(t, "colr blue\ncolor green\ncolor blue\ncolor red\ncolor purple\ncolor blue # note\n")
	if get(f) != "BLUE (file)" {
		t.Errorf("got %s", get(f))
	}
	want := []string{
		"1: colr blue: is not a setting",
		"2: color green: is not a color: red or blue",
		"4: color red: repeats color, set on line 3",
		"5: color purple: repeats color, set on line 3",
		"6: color blue # note: repeats color, set on line 3",
	}
	if got := problems(f); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAKeyWithNoGoodLineTakesItsDefault(t *testing.T) {
	f, _ := read(t, "color green\ncolor\ncolor blue # note\n")
	if get(f) != "RED (default)" || len(f.Bad) != 3 {
		t.Errorf("got %s, %q", get(f), problems(f))
	}
}

func TestSetReplacesTheFirstLineAndRemovesTheOthers(t *testing.T) {
	f, path := read(t, "# mine\ncolr x\ncolor green\n\ncolor blue\n# end\n")
	if changed, err := f.Set("color", "red"); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if want := "# mine\ncolr x\ncolor RED\n\n# end\n"; string(data) != want {
		t.Errorf("got %q, want %q", data, want)
	}
	if got := problems(f); !reflect.DeepEqual(got, []string{"2: colr x: is not a setting"}) {
		t.Errorf("got %q", got)
	}
}

func TestSetAppendsALineAndCreatesTheDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "made", "config")
	f, err := Read(path, settings)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := f.Set("color", "blue"); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "color BLUE\n" {
		t.Errorf("got %q", data)
	}
}

func TestSetRefusesABadValueOrKeyAndChangesNothing(t *testing.T) {
	f, _ := read(t, "color blue\n")
	if changed, err := f.Set("color", "green"); err == nil || changed {
		t.Error("took green")
	}
	if changed, err := f.Set("size", "big"); err == nil || changed {
		t.Error("took size")
	}
	if get(f) != "BLUE (file)" || !reflect.DeepEqual(f.lines, []string{"color blue"}) {
		t.Errorf("got %s, %q", get(f), f.lines)
	}
}

func TestResetRemovesEveryLineOfTheKey(t *testing.T) {
	f, path := read(t, "# mine\ncolor blue\ncolor x\nother y\n")
	if !f.Reset("color") {
		t.Error("Reset said nothing changed")
	}
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "# mine\nother y\n" {
		t.Errorf("got %q", data)
	}
}

func TestSetAndResetSayWhenTheLinesStayTheSame(t *testing.T) {
	f, _ := read(t, "# mine\ncolor BLUE\n")
	if changed, err := f.Set("color", "blue"); err != nil || changed {
		t.Error(changed, err)
	}
	if f.Reset("size") {
		t.Error("Reset of a key with no line said it changed")
	}
}

func TestSetAndResetChangeLinesTheValueDoesNotShow(t *testing.T) {
	// A repeat of the value in effect.
	f, _ := read(t, "color BLUE\ncolor RED\n")
	if changed, err := f.Set("color", "blue"); err != nil || !changed {
		t.Error(changed, err)
	}
	if !reflect.DeepEqual(f.lines, []string{"color BLUE"}) || f.Bad != nil {
		t.Errorf("got %q, %q", f.lines, problems(f))
	}
	// A key whose only line is bad, so it takes its default.
	f, _ = read(t, "color green\n")
	if !f.Reset("color") {
		t.Error("Reset of a bad line said nothing changed")
	}
	if len(f.lines) != 0 || f.Bad != nil {
		t.Errorf("got %q, %q", f.lines, problems(f))
	}
}

func TestWriteKeepsAFileOfCommentsAndRemovesAnEmptyOne(t *testing.T) {
	f, path := read(t, "# mine\n\ncolor blue\n")
	f.Reset("color")
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "# mine\n\n" {
		t.Errorf("got %q", data)
	}
	f, path = read(t, "\ncolor blue\n")
	f.Reset("color")
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
	// With no file, there is nothing to remove.
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Error(err)
	}
}

func TestWriteKeepsTheModeAndWritesThroughASymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "managed")
	if err := os.WriteFile(target, []byte("color blue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	f, err := Read(path, settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Set("color", "red"); err != nil {
		t.Fatal(err)
	}
	if err := f.Write(history.New(t.TempDir(), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "color RED\n" {
		t.Errorf("the target holds %q", data)
	}
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
}
