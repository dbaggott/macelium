// Package shellenv reads the environment the user's login shell ends with,
// as a new terminal would have it.
package shellenv

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dbaggott/macelium/internal/run"
)

// Timeout is how long the login shell has to print its environment.
var Timeout = 10 * time.Second

// processOnly are the variables that describe the shell process that printed
// the environment, not the user's settings.
var processOnly = []string{"SHLVL", "_", "PWD", "OLDPWD"}

// Read runs the user's login shell as a login, interactive shell, with
// nothing on stdin, and returns the environment it ends with, as
// NAME=value entries, leaving out processOnly. It fails when the shell
// can't be found, runs past Timeout, exits non-zero, or prints no
// environment. accountShell returns the shell the system has for a user, for
// a process with no $SHELL.
func Read(accountShell func(username string) (string, error)) ([]string, error) {
	shell, err := LoginShell(accountShell)
	if err != nil {
		return nil, err
	}
	marker, err := newMarker()
	if err != nil {
		return nil, err
	}
	// Files, not pipes, take the shell's output, so that a process its
	// profile starts in the background, holding the output open, neither
	// keeps the read waiting nor is killed with the shell's process group.
	out, err := os.CreateTemp("", "macelium-shell-env")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(out.Name()) }()
	defer out.Close()
	errs, err := os.CreateTemp("", "macelium-shell-env-errors")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(errs.Name()) }()
	defer errs.Close()
	status, timedOut := run.Bounded(Timeout, func(cmd *exec.Cmd) {
		cmd.Stdout, cmd.Stderr = out, errs
		// Away from any terminal: an interactive shell in the background of one
		// stops until it is brought to the front.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}, shell, "-l", "-i", "-c", "printf %s "+marker+"; /usr/bin/env -0; printf %s "+marker)
	switch {
	case timedOut:
		return nil, fmt.Errorf("%s did not print its environment within %s", shell, Timeout)
	case status != 0:
		printed, _ := os.ReadFile(errs.Name())
		return nil, errors.New(run.Failure(shell+" -l -i -c", lastLine(string(printed)), status))
	}
	printed, err := os.ReadFile(out.Name())
	if err != nil {
		return nil, err
	}
	return Parse(printed, marker, shell)
}

// Parse returns the environment out holds between two markers,
// NUL-separated, as NAME=value entries, leaving out processOnly. What comes
// before and after the markers is what the shell's profile and logout
// scripts printed, and is ignored. shell names the shell in its errors.
func Parse(out []byte, marker, shell string) ([]string, error) {
	_, rest, found := bytes.Cut(out, []byte(marker))
	printed, _, closed := bytes.Cut(rest, []byte(marker))
	if !found || !closed {
		return nil, fmt.Errorf("%s printed no environment", shell)
	}
	var env []string
	for _, entry := range strings.Split(string(printed), "\x00") {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" || slices.Contains(processOnly, name) {
			continue
		}
		env = append(env, entry)
	}
	if len(env) == 0 {
		return nil, fmt.Errorf("%s printed an empty environment", shell)
	}
	return env, nil
}

// Replace makes env this process's environment, keeping the values this
// process has for processOnly.
func Replace(env []string) {
	kept := map[string]string{}
	for _, name := range processOnly {
		if v, ok := os.LookupEnv(name); ok {
			kept[name] = v
		}
	}
	os.Clearenv()
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		os.Setenv(name, value)
	}
	for name, v := range kept {
		os.Setenv(name, v)
	}
}

// LoginShell returns the user's login shell: $SHELL, else the one accountShell
// returns, as Read takes it.
func LoginShell(accountShell func(username string) (string, error)) (string, error) {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell, nil
	}
	u, err := user.Current()
	if err != nil {
		return "", fmt.Errorf("SHELL is not set, and the user is unknown: %w", err)
	}
	shell, err := accountShell(u.Username)
	if err != nil {
		return "", fmt.Errorf("SHELL is not set, and %w", err)
	}
	return shell, nil
}

// newMarker returns a string the shell's profile is unlikely to print.
func newMarker() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "macelium-environment-" + hex.EncodeToString(b), nil
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\n")
	return s[strings.LastIndex(s, "\n")+1:]
}
