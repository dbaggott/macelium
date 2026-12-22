// Package chezmoi runs chezmoi. Every call macelium makes to it is here, one
// function per question it asks, so that a chezmoi release that changes one
// of them changes this package alone. boundary_test.go fails on a call made
// anywhere else, and on any call to chezmoi state, whose format is chezmoi's
// own.
package chezmoi

import (
	"bytes"
	"errors"
	"os"
	"os/exec"

	"github.com/dbaggott/macelium/internal/run"
)

// command is what runs chezmoi: its name on PATH, or its path.
var command = "chezmoi"

// SetCommand sets what runs chezmoi.
func SetCommand(c string) { command = c }

// Runner runs a command the way its caller runs commands that hold the
// terminal or are logged as a step, and returns its exit status.
type Runner func(name string, args ...string) int

// Installed reports whether chezmoi is on PATH.
func Installed() bool { return run.Lookable(command) }

// ConfiguredSource returns the source directory chezmoi's config names, and
// chezmoi's errors apart, as it may warn on stderr and still exit 0, and its
// exit status.
func ConfiguredSource() (source, errs string, status int) {
	return run.SplitInput(os.Stdin, command, "source-path")
}

// SourcePath runs chezmoi source-path with args, which end with the targets,
// and returns its output and its exit status. Its errors are left out, as
// chezmoi warns on stderr, of a stale config say.
func SourcePath(args ...string) (string, int) {
	return run.Output(command, append([]string{"source-path"}, args...)...)
}

// Managed runs chezmoi managed with args, and returns its output and errors
// apart, and its exit status.
func Managed(args ...string) (stdout, stderr string, status int) {
	return run.Split(command, append([]string{"managed"}, args...)...)
}

// Ignored returns the targets the source's .chezmoiignore leaves out here,
// and chezmoi's errors apart, and its exit status.
func Ignored() (stdout, stderr string, status int) {
	return run.Split(command, "ignored")
}

// Status runs chezmoi status with args, and returns its output and errors
// apart, and its exit status.
func Status(args ...string) (stdout, stderr string, status int) {
	return run.Split(command, append([]string{"status"}, args...)...)
}

// StatusFrom is Status reading the source in source instead of the one
// chezmoi's config names.
func StatusFrom(source string, args ...string) (stdout, stderr string, status int) {
	return run.Split(command, append([]string{"--source", source, "status"}, args...)...)
}

// Diff runs chezmoi diff with args, and returns its output and errors apart,
// and its exit status.
func Diff(args ...string) (stdout, stderr string, status int) {
	return run.Split(command, append([]string{"diff"}, args...)...)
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
	cmd := run.Command(command, append([]string{"cat"}, args...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, command + ": command not found", 127
	}
	return out.Bytes(), errs.String(), run.Status(err)
}

// Add runs chezmoi add with args, and returns its output and errors
// together, and its exit status.
func Add(args ...string) (string, int) {
	return run.Capture(nil, command, append([]string{"add"}, args...)...)
}

// Data runs chezmoi data with args, and returns its output, its errors left
// out, and its exit status.
func Data(args ...string) (string, int) {
	return run.Output(command, append([]string{"data"}, args...)...)
}

// Init runs chezmoi init with args through r.
func Init(r Runner, args ...string) int {
	return r(command, append([]string{"init"}, args...)...)
}

// Apply runs chezmoi apply with args through r.
func Apply(r Runner, args ...string) int {
	return r(command, append([]string{"apply"}, args...)...)
}
