package app

import (
	"io"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ui"
)

// executor is a session as the components' resolutions run through it.
type executor struct{ s *Session }

var _ component.Executor = executor{}

func (s *Session) executor() executor { return executor{s} }

func (x executor) Out() io.Writer                  { return x.s.Out }
func (x executor) Err() io.Writer                  { return x.s.Err }
func (x executor) UI() ui.Printer                  { return x.s.ui() }
func (x executor) Warn(lines string)               { x.s.warn(lines) }
func (x executor) HasTerminal() bool               { return x.s.hasTerminal() }
func (x executor) Confirm(q string, def bool) bool { return x.s.confirm(q, def) == 0 }
func (x executor) Interactive(name string, args ...string) int {
	return x.s.interactive(name, args...)
}
func (x executor) LoggedStep(name string, argv ...string) int {
	return x.s.runLoggedStep(name, command(argv...))
}
func (x executor) FailedStep(name, why string) {
	x.s.ui().Step(name)
	x.s.println("Failed: " + why)
	x.s.recordStep(name, "failed")
}
func (x executor) LoggedStepInput(name, input string, argv ...string) int {
	st := command(argv...)
	st.stdin = strings.NewReader(input)
	return x.s.runLoggedStep(name, st)
}
