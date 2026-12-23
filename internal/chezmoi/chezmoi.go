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
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
)

// Name is chezmoi's file name, and the command that runs the one on PATH.
const Name = "chezmoi"

// command is what runs chezmoi: its name on PATH, or its path.
var command = Name

// SetCommand sets what runs chezmoi.
func SetCommand(c string) { command = c }

// Runs reports whether the chezmoi at path runs here, and returns what it
// printed.
func Runs(path string) (string, bool) {
	out, status := run.Capture(nil, path, "--version")
	return out, status == 0
}

// Runner runs a command the way its caller runs commands that hold the
// terminal or are logged as a step, and returns its exit status.
type Runner func(name string, args ...string) int

// Installed reports whether there is a chezmoi to run.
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

// Status runs chezmoi status with flags on targets alone, not on what a folder
// among them holds, and returns its output and errors apart, and its exit
// status. With no targets it runs nothing, as chezmoi would take none for all
// of them.
func Status(targets []string, flags ...string) (stdout, stderr string, status int) {
	return onTargets("status", targets, flags)
}

// StatusFrom is Status of target, reading the source in source instead of the
// one chezmoi's config names.
func StatusFrom(source, target string) (stdout, stderr string, status int) {
	return run.Split(command, "--source", source, "status", target)
}

// Diff is Status for chezmoi diff.
func Diff(targets []string, flags ...string) (stdout, stderr string, status int) {
	return onTargets("diff", targets, flags)
}

// maxTargets is how many bytes of targets one call gets. macOS takes 1 MB of
// arguments and environment, and an external can hold thousands of files.
const maxTargets = 256 << 10

// onTargets runs a chezmoi command with flags on targets, in as many calls as
// they need, up to the first that fails.
func onTargets(name string, targets, flags []string) (stdout, stderr string, status int) {
	var out, errs []string
	for len(targets) > 0 && status == 0 {
		n, size := 0, 0
		for n < len(targets) && (n == 0 || size+len(targets[n]) < maxTargets) {
			size += len(targets[n]) + 1
			n++
		}
		var o, e string
		o, e, status = run.Split(command, slices.Concat([]string{name}, flags, []string{"--recursive=false"}, targets[:n])...)
		if o != "" {
			out = append(out, o)
		}
		if e != "" {
			errs = append(errs, e)
		}
		targets = targets[n:]
	}
	return strings.Join(out, "\n"), strings.Join(errs, "\n"), status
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

// Apply runs chezmoi apply with flags through r, on targets alone, not on what
// a folder among them holds. With no targets it runs nothing, as chezmoi would
// take none for all of them.
func Apply(r Runner, targets []string, flags ...string) int {
	if len(targets) == 0 {
		return 0
	}
	return r(command, slices.Concat([]string{"apply"}, flags, []string{"--recursive=false"}, targets)...)
}
