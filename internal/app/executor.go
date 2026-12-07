package app

import (
	"io"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/term"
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
func (x executor) Pick(m term.Menu) (int, bool) {
	i, ok := x.s.pick(m)
	answer := "no answer"
	if ok {
		answer = m.Choices[i].Label
	}
	x.s.record(m.Question + " " + answer)
	return i, ok
}
func (x executor) Interactive(name string, args ...string) int {
	return x.s.interactive(name, args...)
}
func (x executor) LoggedStep(name string, argv ...string) int {
	return x.s.runLoggedStep(name, command(argv...))
}
func (x executor) Attempt(name, refusal string, argv ...string) (int, bool) {
	status, output := x.s.runStepOutput(name, command(argv...))
	refused := status != 0 && strings.Contains(output, refusal)
	if refused {
		x.s.stepResults[len(x.s.stepResults)-1].result = "refused"
	}
	return status, refused
}
func (x executor) FailedStep(name, why string) {
	x.s.ui().Step(name)
	x.s.println("Failed: " + why)
	x.s.recordFailure(name, why)
}
func (x executor) Failed(name, why string) { x.s.recordFailure(name, why) }
func (x executor) NotRun(name string)      { x.s.notRun = append(x.s.notRun, name) }
func (x executor) Failures() []string {
	var names []string
	for _, r := range x.s.stepResults {
		if r.result == "failed" {
			names = append(names, r.name)
		}
	}
	return names
}
func (x executor) LoggedStepOutput(name, input string, argv ...string) (int, string) {
	st := command(argv...)
	st.stdin = strings.NewReader(input)
	status, output, _ := x.s.runStep(name, st)
	if status == 0 {
		x.s.recordStep(name, "ok")
	}
	return status, output
}
func (x executor) LoggedStepInput(name, input string, argv ...string) int {
	st := command(argv...)
	st.stdin = strings.NewReader(input)
	return x.s.runLoggedStep(name, st)
}
