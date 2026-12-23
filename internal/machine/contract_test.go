package machine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect a Mac's wording, whatever they run on.
func init() {
	wording.SetMachine("Mac")
	wording.SetUpgrade("brew upgrade macelium")
}

// withContract writes the contract file under a new home folder, holding
// text, and returns the home folder.
func withContract(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(ContractFile(home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ContractFile(home), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// knowing has this macelium read and write contracts up to known for the
// test.
func knowing(t *testing.T, known int) {
	was := KnownContract
	KnownContract = known
	t.Cleanup(func() { KnownContract = was })
}

func TestReadContractWithNoFileIsTheBaseContract(t *testing.T) {
	if got, err := ReadContract(t.TempDir()); got != BaseContract || err != nil {
		t.Fatalf("got %d, %v", got, err)
	}
}

func TestReadContractTakesCommentsAndBlankLines(t *testing.T) {
	home := withContract(t, "# this Mac's files\n\ncontract 1\n")
	if got, err := ReadContract(home); got != 1 || err != nil {
		t.Fatalf("got %d, %v", got, err)
	}
}

func TestReadContractRefusesANewerOneFirstAsAnUpgrade(t *testing.T) {
	for _, text := range []string{"contract 4\n", "something_newer yes\ncontract 4\n", "contract 99999999999999999999\n"} {
		_, err := ReadContract(withContract(t, text))
		if !errors.As(err, new(NewerContractError)) {
			t.Fatalf("%q: got %v, not a newer contract", text, err)
		}
	}
	_, err := ReadContract(withContract(t, "contract 4\n"))
	const want = "~/.config/macelium/contract is written to Mac contract 4, and this macelium reads Mac contract 3: upgrade macelium (`brew upgrade macelium`)"
	if err.Error() != want {
		t.Fatalf("got %q", err)
	}
}

func TestReadContractRefusesAFileThatDeclaresNoneItReads(t *testing.T) {
	for text, want := range map[string]string{
		"contract two\n":           "~/.config/macelium/contract: contract two: not a contract number",
		"contract\n":               "~/.config/macelium/contract: contract : not a contract number",
		"":                         "~/.config/macelium/contract has no `contract <n>` line naming the contract this Mac's files are written to",
		"contract 1\nextra\n":      "~/.config/macelium/contract holds more than its `contract <n>` line:\n~/.config/macelium/contract:2: extra",
		"contract 1\ncontract 1\n": "~/.config/macelium/contract:2: contract is declared more than once",
		"contract 1 $HOME\n":       "~/.config/macelium/contract declares its contract wrongly:\n~/.config/macelium/contract:1: contract: takes only plain words, not expansions, redirections or other shell syntax",
	} {
		_, err := ReadContract(withContract(t, text))
		if err == nil || err.Error() != want || errors.As(err, new(NewerContractError)) {
			t.Errorf("%q: got %v, want %q", text, err, want)
		}
	}
}

func TestWriteFileRaisesTheContractBeforeWritingAndRecordsBoth(t *testing.T) {
	knowing(t, 2)
	home := t.TempDir()
	state := filepath.Join(home, ".local/state/macelium")
	ignored := filepath.Join(home, ".config/macelium/ignored")
	rec := history.New(home, state)
	if err := WriteFile(rec, "ignored-list", history.Asked, home, 2, ignored, "pattern\t~/.zsh/*\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadContract(home); got != 2 || err != nil {
		t.Fatalf("contract: got %d, %v", got, err)
	}
	if _, err := rec.End(history.Status{State: history.Finished}); err != nil {
		t.Fatal(err)
	}
	runs, err := history.Runs(state)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs: %v, %v", runs, err)
	}
	var paths []string
	for _, e := range runs[0].Entries {
		paths = append(paths, e.Path)
	}
	if len(paths) != 2 || paths[0] != ".config/macelium/contract" || paths[1] != ".config/macelium/ignored" {
		t.Fatalf("entries: %v", paths)
	}

	// Under the raised contract, a write at it leaves the contract file be.
	rec = history.New(home, state)
	if err := WriteFile(rec, "ignored-list", history.Asked, home, 2, ignored, "pattern\t~/.ssh/*\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.End(history.Status{State: history.Finished}); err != nil {
		t.Fatal(err)
	}
	if runs, _ = history.Runs(state); len(runs[0].Entries) != 1 || runs[0].Entries[0].Path != ".config/macelium/ignored" {
		t.Fatalf("entries: %v", runs[0].Entries)
	}
}

func TestWriteFileThatFailsLeavesTheContractRaised(t *testing.T) {
	knowing(t, 2)
	home := t.TempDir()
	rec := history.New(home, filepath.Join(home, ".local/state/macelium"))
	// A file where the content's folder would be.
	blocked := filepath.Join(home, "blocked")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(rec, "test", history.Asked, home, 2, filepath.Join(blocked, "file"), "x"); err == nil {
		t.Fatal("the content's write did not fail")
	}
	if got, err := ReadContract(home); got != 2 || err != nil {
		t.Fatalf("contract: got %d, %v", got, err)
	}
}

func TestWriteFileAtTheBaseContractWritesNoContractFile(t *testing.T) {
	home := t.TempDir()
	rec := history.New(home, filepath.Join(home, ".local/state/macelium"))
	if err := WriteFile(rec, "test", history.Asked, home, BaseContract, filepath.Join(home, ".config/macelium/ignored"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ContractFile(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the contract file: %v", err)
	}
}
