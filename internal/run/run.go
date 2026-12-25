// Package run runs the commands macelium drives.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// localBin is where VS Code's own installer puts its command, and others
// theirs, which the background service's PATH lacks on Apple silicon.
const localBin = "/usr/local/bin"

// brewPath returns the PATH brew runs with: this process's, with localBin
// last when it lacks it, so brew finds the same editor and package managers
// in the background service as in a terminal.
func brewPath() string {
	path := os.Getenv("PATH")
	switch {
	case path == "":
		return localBin
	case slices.Contains(filepath.SplitList(path), localBin):
		return path
	}
	return path + string(filepath.ListSeparator) + localBin
}

// LookBrewPath returns the path of the first of names on the PATH brew runs
// with, or "" when none is.
func LookBrewPath(names ...string) string {
	for _, name := range names {
		for _, dir := range filepath.SplitList(brewPath()) {
			if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				return path
			}
		}
	}
	return ""
}

// Command is exec.Command, giving brew the PATH brewPath returns.
func Command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	if name == "brew" {
		cmd.Env = append(os.Environ(), "PATH="+brewPath())
	}
	return cmd
}

// Capture runs a command with stdin, or nothing when stdin is nil, and
// returns its output and errors together, without trailing newlines, and its
// exit status.
func Capture(stdin io.Reader, name string, args ...string) (string, int) {
	return CaptureIn("", stdin, name, args...)
}

// CaptureIn is Capture with dir as the command's working directory, or
// this process's when dir is "".
func CaptureIn(dir string, stdin io.Reader, name string, args ...string) (string, int) {
	cmd := Command(name, args...)
	cmd.Dir = dir
	cmd.Stdin = stdin
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return name + ": command not found", 127
	}
	return strings.TrimRight(out.String(), "\n"), Status(err)
}

// Bounded runs a command within timeout, in a process group of its own that
// is killed when the timeout passes, so whatever it started ends with it.
// set is given the command before it starts, to set its directory,
// environment and outputs, and to start a session of its own rather than a
// process group. It returns the command's exit status and whether
// it ran past timeout.
func Bounded(timeout time.Duration, set func(*exec.Cmd), name string, args ...string) (status int, timedOut bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	set(cmd)
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	return Status(err), ctx.Err() != nil
}

// Output runs a command with nothing on stdin, and returns its output
// without trailing newlines, its errors left out, and its exit status.
func Output(name string, args ...string) (string, int) {
	cmd := Command(name, args...)
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return "", 127
	}
	return strings.TrimRight(string(out), "\n"), Status(err)
}

// Split runs a command with nothing on stdin, and returns its output and
// its errors apart, each without trailing newlines, and its exit status.
func Split(name string, args ...string) (stdout, stderr string, status int) {
	return SplitInput(nil, name, args...)
}

// SplitInput is Split with stdin on the command's stdin.
func SplitInput(stdin io.Reader, name string, args ...string) (stdout, stderr string, status int) {
	cmd := Command(name, args...)
	cmd.Stdin = stdin
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return "", name + ": command not found", 127
	}
	return strings.TrimRight(out.String(), "\n"), strings.TrimRight(errs.String(), "\n"), Status(err)
}

// Status returns the exit status a command's error stands for: 0 for none,
// 128 plus the signal for one killed by a signal, and 127 for one that could
// not start.
func Status(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return exit.ExitCode()
	}
	return 127
}

// credentials matches the user name and password in an http or https URL, and
// the password in an ssh one. A password can hold an @, so it ends at the last
// one before the path.
var credentials = regexp.MustCompile(`(?i)\b(?:(https?://)[^/\s]*@|(ssh://[^/\s:@]*):[^/\s]*(@))`)

// HideCredentials returns text with the credentials taken out of each URL in
// it: the password, and over HTTP the user name too, which can be a token. An
// SSH URL's user name is no secret, and stays.
func HideCredentials(text string) string {
	return credentials.ReplaceAllString(text, "$1$2$3")
}

// Failure describes a command that failed: its name, its exit status, then
// whatever it printed, with no URL's credentials.
func Failure(command, out string, status int) string {
	s := fmt.Sprintf("`%s` exited %d", command, status)
	if out != "" {
		s += ":\n" + HideCredentials(out)
	}
	return s
}

// OneLine returns a failure's description on one line: its first line, then its
// last when it has more.
func OneLine(detail string) string {
	lines := strings.Split(detail, "\n")
	first, last := lines[0], lines[len(lines)-1]
	if first == last {
		return first
	}
	return first + " " + last
}

// Lookable reports whether the command is on PATH.
func Lookable(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// EditArgv returns the command that edits path, as a name then its
// arguments: $VISUAL, else $EDITOR, else vi, run by sh, so the variable can
// carry arguments of its own.
func EditArgv(path string) []string {
	editor := "vi"
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if e := os.Getenv(name); e != "" {
			editor = e
			break
		}
	}
	return []string{"sh", "-c", editor + ` "$1"`, "sh", path}
}
