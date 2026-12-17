// Package chezmoi runs chezmoi. Every call macelium makes to it is here, one
// function per question it asks, so that a chezmoi release that changes one
// of them changes this package alone. boundary_test.go fails on a call made
// anywhere else, and on any call to chezmoi state, whose format is chezmoi's
// own.
package chezmoi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/dbaggott/macelium/internal/run"
)

const name = "chezmoi"

// Runner runs a command the way its caller runs commands that hold the
// terminal or are logged as a step, and returns its exit status.
type Runner func(name string, args ...string) int

// Installed reports whether chezmoi is on PATH.
func Installed() bool { return run.Lookable(name) }

// ConfiguredSource returns the source directory chezmoi's config names, and
// chezmoi's errors apart, as it may warn on stderr and still exit 0, and its
// exit status.
func ConfiguredSource() (source, errs string, status int) {
	return run.SplitInput(os.Stdin, name, "source-path")
}

// SourcePath runs chezmoi source-path with args, which end with the targets,
// and returns its output and its exit status. Its errors are left out, as
// chezmoi warns on stderr, of a stale config say.
func SourcePath(args ...string) (string, int) {
	return run.Output(name, append([]string{"source-path"}, args...)...)
}

// Managed runs chezmoi managed with args, and returns its output and errors
// apart, and its exit status.
func Managed(args ...string) (stdout, stderr string, status int) {
	return run.Split(name, append([]string{"managed"}, args...)...)
}

// Ignored returns the targets the source's .chezmoiignore leaves out here,
// and chezmoi's errors apart, and its exit status.
func Ignored() (stdout, stderr string, status int) {
	return run.Split(name, "ignored")
}

// Status runs chezmoi status with args, and returns its output and errors
// apart, and its exit status.
func Status(args ...string) (stdout, stderr string, status int) {
	return run.Split(name, append([]string{"status"}, args...)...)
}

// StatusFrom is Status reading the source in source instead of the one
// chezmoi's config names.
func StatusFrom(source string, args ...string) (stdout, stderr string, status int) {
	return run.Split(name, append([]string{"--source", source, "status"}, args...)...)
}

// Diff runs chezmoi diff with args, and returns its output and errors apart,
// and its exit status.
func Diff(args ...string) (stdout, stderr string, status int) {
	return run.Split(name, append([]string{"diff"}, args...)...)
}

// Cat returns the contents chezmoi renders for target, exactly as it printed
// them, its errors apart, and its exit status.
func Cat(target string) (stdout []byte, stderr string, status int) {
	return cat(target)
}

// CatFrom is Cat reading the source in source instead of the one chezmoi's
// config names.
func CatFrom(source, target string) (stdout []byte, stderr string, status int) {
	return cat("--source", source, target)
}

func cat(args ...string) (stdout []byte, stderr string, status int) {
	cmd := run.Command(name, append([]string{"cat"}, args...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, name + ": command not found", 127
	}
	return out.Bytes(), errs.String(), run.Status(err)
}

// DumpEntry is what chezmoi dump --format=json reports for one target: its type
// ("file", "dir", "symlink") and its permission bits with umask applied.
type DumpEntry struct {
	Type string `json:"type"`
	Perm uint32 `json:"perm"`
}

// Dump runs chezmoi dump --format=json on targets without recursing into
// folders, and returns each target's entry keyed by its path from the home
// directory.
func Dump(targets ...string) (map[string]DumpEntry, string, int) {
	return dump(nil, targets)
}

// DumpFrom is Dump reading the source in source instead of the one chezmoi's
// config names.
func DumpFrom(source string, targets ...string) (map[string]DumpEntry, string, int) {
	return dump([]string{"--source", source}, targets)
}

func dump(prefix, targets []string) (map[string]DumpEntry, string, int) {
	if len(targets) == 0 {
		return nil, "", 0
	}
	args := append(append([]string{}, prefix...), "dump", "--format=json", "--recursive=false")
	out, errs, status := run.Split(name, append(args, targets...)...)
	if status != 0 {
		return nil, errs, status
	}
	var entries map[string]DumpEntry
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		return nil, fmt.Sprintf("chezmoi dump printed no JSON: %v", err), 1
	}
	return entries, errs, 0
}

// Add runs chezmoi add with args, and returns its output and errors
// together, and its exit status.
func Add(args ...string) (string, int) {
	return run.Capture(nil, name, append([]string{"add"}, args...)...)
}

// Data runs chezmoi data with args, and returns its output, its errors left
// out, and its exit status.
func Data(args ...string) (string, int) {
	return run.Output(name, append([]string{"data"}, args...)...)
}

// Init runs chezmoi init with args through r.
func Init(r Runner, args ...string) int {
	return r(name, append([]string{"init"}, args...)...)
}

// Apply runs chezmoi apply with args through r.
func Apply(r Runner, args ...string) int {
	return r(name, append([]string{"apply"}, args...)...)
}
