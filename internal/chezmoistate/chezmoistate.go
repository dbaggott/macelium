// Package chezmoistate reads what chezmoi recorded of the targets it
// wrote, which tells a file chezmoi wrote from one it found on this Mac.
package chezmoistate

import (
	"encoding/json"
	"os"

	"github.com/dbaggott/macelium/internal/run"
)

// Entry is what chezmoi recorded of a target when it last wrote it. A
// directory's entry has no contents hash.
type Entry struct {
	ContentsSHA256 string `json:"contentsSHA256"`
}

// Read returns chezmoi's entry of each target it has written, by path, from
// chezmoi state dump, or nil when it cannot be read.
func Read() map[string]Entry {
	out, status := run.Output("chezmoi", "state", "dump", "--format=json")
	if status != 0 {
		return nil
	}
	var state struct {
		EntryState map[string]Entry `json:"entryState"`
	}
	if json.Unmarshal([]byte(out), &state) != nil {
		return nil
	}
	if state.EntryState == nil {
		return map[string]Entry{}
	}
	return state.EntryState
}

// NeverWritten reports whether target is a file on this Mac of which
// recorded, as Read returns it, has no entry: one chezmoi found there, not
// one it wrote. A directory is not one, since a change to its mode loses
// nothing in it. With recorded nil, which cannot tell, it is false.
func NeverWritten(recorded map[string]Entry, target string) bool {
	if recorded == nil {
		return false
	}
	if _, ok := recorded[target]; ok {
		return false
	}
	info, err := os.Lstat(target)
	return err == nil && !info.IsDir()
}
