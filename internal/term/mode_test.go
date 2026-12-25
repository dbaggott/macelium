package term

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestATerminalAsksWhenItsEchoGoesOffWhileItTakesLines(t *testing.T) {
	var lines, secret, raw unix.Termios
	lines.Lflag = unix.ICANON | unix.ECHO
	secret.Lflag = unix.ICANON
	for _, c := range []struct {
		name        string
		before, now unix.Termios
		want        string
	}{
		{"unchanged", lines, lines, ""},
		{"a secret", lines, secret, "a secret"},
		{"echo off from the start", secret, secret, ""},
		{"raw mode", lines, raw, ""},
	} {
		if got := asks(c.before, c.now); got != c.want {
			t.Errorf("%s: asks for %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNoTerminalNeverAsks(t *testing.T) {
	if (Mode{}).Asking() != "" {
		t.Error("asks with no terminal")
	}
}
