package driftcheck

import (
	"embed"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dbaggott/macelium/internal/paths"
)

// Message is what a new shell reads of the last drift check: the line to print,
// or "", and when the next check is overdue, for the shell to start one.
type Message struct {
	Line    string
	Overdue time.Time
}

// messageFile is the file a Message is in, which the shells' parts name too.
func messageFile(stateDir string) string { return filepath.Join(stateDir, "drift-check") }

// overdueLine is a time the shells' parts take.
var overdueLine = regexp.MustCompile(`^[1-9][0-9]+$`)

// ReadMessage returns the last Message written, or false when there is none, or
// none that can be read.
func ReadMessage(stateDir string) (Message, bool) {
	data, err := os.ReadFile(messageFile(stateDir))
	overdue, line, _ := strings.Cut(strings.TrimSuffix(string(data), "\n"), "\n")
	if err != nil || !overdueLine.MatchString(overdue) {
		return Message{}, false
	}
	seconds, err := strconv.ParseInt(overdue, 10, 64)
	return Message{Line: line, Overdue: time.Unix(seconds, 0)}, err == nil
}

// Write writes m for new shells to read, with any control character of its line
// left out, since a terminal would act on it: the time, in seconds since 1970,
// then the line.
func (m Message) Write(stateDir string) error {
	line := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, m.Line)
	return paths.WriteAtomic(messageFile(stateDir), []byte(strconv.FormatInt(m.Overdue.Unix(), 10)+"\n"+line+"\n"), 0o644)
}

//go:embed shell
var parts embed.FS
