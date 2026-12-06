// Package chezmoistate reads what chezmoi recorded of the targets it
// wrote, which tells a file chezmoi wrote from one it found on this Mac.
package chezmoistate

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// Entry is what chezmoi recorded of a target when it last wrote it. A
// directory's entry has no contents hash.
type Entry struct {
	ContentsSHA256 string `json:"contentsSHA256"`
}

// Read returns chezmoi's entry of each target it has written, by path, from
// chezmoi state dump.
func Read() (map[string]Entry, error) {
	const command = "chezmoi state dump --format=json"
	out, errs, status := run.Split("chezmoi", "state", "dump", "--format=json")
	if status != 0 {
		return nil, errors.New(run.Failure(command, strings.TrimSpace(errs), status))
	}
	var state struct {
		EntryState map[string]Entry `json:"entryState"`
	}
	if err := json.Unmarshal([]byte(out), &state); err != nil {
		return nil, errors.New(command + " printed no JSON: " + err.Error())
	}
	return state.EntryState, nil
}

// NeverWritten reports whether target, which chezmoi status lists under
// code, is on this Mac with no entry in recorded, and chezmoi apply would
// replace or remove it. A directory that stays one is not, since only its
// mode changes; one the state repo removes, or has a file or a symlink in
// place of, is, with all it holds.
func NeverWritten(recorded map[string]Entry, code, target string) bool {
	if code != " M" && code != " D" {
		return false
	}
	if _, ok := recorded[target]; ok {
		return false
	}
	info, err := os.Lstat(target)
	if err != nil {
		return false
	}
	if !info.IsDir() || code == " D" {
		return true
	}
	source, status := run.Output("chezmoi", "source-path", target)
	return status != 0 || !paths.IsDir(source)
}
