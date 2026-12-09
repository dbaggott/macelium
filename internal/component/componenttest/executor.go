// Package componenttest is what the components' tests share.
package componenttest

import (
	"bytes"
	"github.com/dbaggott/macelium/internal/history"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// Executor is a component.Executor writing to a buffer. It answers each
// question with Answer, recording it, keeps the warnings, and runs commands
// off the terminal.
type Executor struct {
	Output   bytes.Buffer
	Terminal bool
	Answer   bool
	Asked    []string
	Warnings []string
	// Failed steps, each "<name>: <why>", and the steps not run.
	Failure, Unrun []string
	// Record is History's, made on first use for $HOME, as a session's is.
	Record *history.Record
}

func (x *Executor) History() *history.Record {
	if x.Record == nil {
		home := os.Getenv("HOME")
		x.Record = history.New(home, filepath.Join(home, ".local/state/macelium"))
	}
	return x.Record
}

func (x *Executor) Out() io.Writer { return &x.Output }
func (x *Executor) Err() io.Writer { return &x.Output }
func (x *Executor) UI() ui.Printer { return ui.New(&x.Output, false) }
func (x *Executor) Warn(lines string) {
	if lines != "" {
		x.Warnings = append(x.Warnings, lines)
	}
}
func (x *Executor) HasTerminal() bool { return x.Terminal }
func (x *Executor) Confirm(question string, _ bool) bool {
	x.Asked = append(x.Asked, question)
	return x.Answer
}
func (x *Executor) Pick(m term.Menu) (int, bool) {
	x.Asked = append(x.Asked, m.Question)
	return 0, x.Answer
}
func (x *Executor) Interactive(name string, args ...string) int {
	cmd := run.Command(name, args...)
	cmd.Stdout, cmd.Stderr = &x.Output, &x.Output
	return run.Status(cmd.Run())
}
func (x *Executor) LoggedStep(_ string, argv ...string) int {
	return x.Interactive(argv[0], argv[1:]...)
}
func (x *Executor) FailedStep(name, why string) {
	x.UI().Step(name)
	x.Output.WriteString("Failed: " + why + "\n")
	x.Failed(name, why)
}
func (x *Executor) Failed(name, why string) { x.Failure = append(x.Failure, name+": "+why) }
func (x *Executor) NotRun(name string)      { x.Unrun = append(x.Unrun, name) }
func (x *Executor) Failures() []string {
	names := make([]string, len(x.Failure))
	for i, f := range x.Failure {
		names[i], _, _ = strings.Cut(f, ": ")
	}
	return names
}
func (x *Executor) LoggedStepOutput(_ string, stdin io.Reader, argv ...string) (int, string) {
	before := x.Output.Len()
	cmd := run.Command(argv[0], argv[1:]...)
	cmd.Stdin = stdin
	cmd.Stdout, cmd.Stderr = &x.Output, &x.Output
	status := run.Status(cmd.Run())
	return status, x.Output.String()[before:]
}
func (x *Executor) LoggedStepInput(_, input string, argv ...string) int {
	cmd := run.Command(argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout, cmd.Stderr = &x.Output, &x.Output
	return run.Status(cmd.Run())
}
