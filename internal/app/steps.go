package app

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// The output lines of a logged step the terminal shows: Homebrew's
// progress.
var shownLine = regexp.MustCompile(`^(Tapping|Installing|Upgrading) |has failed!$`)

// step is a logged step's command: a program and its arguments, with what
// it reads on stdin when not the terminal's, or a function run in a copy of
// the session writing to the step's output, with the name its log gives it.
type step struct {
	argv  []string
	stdin io.Reader
	fn    func(*Session) bool
	label string
}

func command(argv ...string) step { return step{argv: argv} }

func (st step) String() string {
	if st.fn != nil {
		return st.label
	}
	return strings.Join(st.argv, " ")
}

func (s *Session) recordStep(name, result string) {
	s.stepResults = append(s.stepResults, stepResult{name, result})
}

// useStepLog takes the log for the logged steps that follow.
func (s *Session) useStepLog(log string) {
	s.stepLog = log
}

// openStepLog opens the step log to append to, creating its directory, or
// returns nil when it cannot.
func (s *Session) openStepLog() *os.File {
	if s.stepLog == "" {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(s.stepLog), 0o755)
	log, err := os.OpenFile(s.stepLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	return log
}

// record appends what apply asked and was told, and how it ended, to the
// step log: lines, the first after a timestamp and the rest indented under
// it, after the run's header when the run has recorded nothing yet. Only a
// run that set runHeader records. An item is named by its component and
// key (itemRef), never its summary, since the log is world-readable and a
// summary can hold the values that differ.
func (s *Session) record(lines ...string) {
	if s.runHeader == "" || len(lines) == 0 {
		return
	}
	log := s.openStepLog()
	if log == nil {
		return
	}
	defer log.Close()
	var b strings.Builder
	if !s.headerRecorded {
		fmt.Fprintf(&b, "\n"+ui.StepMark+"%s %s\n", timestamp(), s.runHeader)
		s.headerRecorded = true
	}
	fmt.Fprintf(&b, "%s %s\n", timestamp(), lines[0])
	for _, line := range lines[1:] {
		b.WriteString("  " + line + "\n")
	}
	_, _ = log.WriteString(b.String())
}

// recordEnd records how apply ended, as line and the lines after it, with
// the logged steps that failed.
func (s *Session) recordEnd(line string, more ...string) {
	lines := append([]string{line}, more...)
	for _, r := range s.stepResults {
		if r.result == "failed" {
			lines = append(lines, "Failed step: "+r.name)
		}
	}
	s.record(lines...)
}

// itemRef names an item in the log: its component and key.
func itemRef(item component.Item) string {
	return item.Component + " " + item.Key
}

// runTerminalStep runs a step's command on the terminal, which its prompts
// need, and records the step.
func (s *Session) runTerminalStep(name string, argv ...string) bool {
	s.ui().Step(name)
	if s.interactive(argv[0], argv[1:]...) == 0 {
		s.recordStep(name, "ok")
		return true
	}
	s.recordStep(name, "failed")
	return false
}

// runLoggedStep runs a step with its output in the log, showing only
// Homebrew's progress lines and the step's status (term.StepView), records
// the step, and returns its exit status.
func (s *Session) runLoggedStep(name string, st step) int {
	s.ui().Step(fmt.Sprintf("%s (output in %s)", name, s.stepLog))
	log := s.openStepLog()
	if log != nil {
		defer log.Close()
		fmt.Fprintf(log, "\n"+ui.StepMark+"%s %s\n", timestamp(), st)
	}
	onTTY := false
	if f := s.outFile(); f != nil && term.IsTerminal(f) {
		onTTY = true
	}
	cache := ""
	if len(st.argv) > 0 && st.argv[0] == "brew" {
		cache, _ = run.Output("brew", "--cache")
	}

	r, w, err := os.Pipe()
	if err != nil {
		s.recordStep(name, "failed")
		s.printf("Failed: %v\n", err)
		return 1
	}
	status := make(chan int, 1)
	if st.fn != nil {
		child := s.child(w)
		go func() {
			ok := st.fn(child)
			w.Close()
			if ok {
				status <- 0
			} else {
				status <- 1
			}
		}()
	} else {
		cmd := exec.Command(st.argv[0], st.argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, w, w
		if st.stdin != nil {
			cmd.Stdin = st.stdin
		}
		err := cmd.Start()
		w.Close()
		if err != nil {
			code := 1
			if errors.Is(err, exec.ErrNotFound) {
				code = 127
			}
			fmt.Fprintf(io.MultiWriter(logOrDiscard(log), s.Out), "%s: %v\n", st.argv[0], err)
			r.Close()
			s.recordStep(name, "failed")
			s.printf("Failed, exit status %d:\n", code)
			return code
		}
		go func() { status <- run.Status(cmd.Wait()) }()
	}

	var output bytes.Buffer
	lines := make(chan string)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(r)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				output.WriteString(line)
				if log != nil {
					_, _ = log.WriteString(line)
				}
				text := strings.TrimSuffix(line, "\n")
				if shownLine.MatchString(text) {
					lines <- text
				}
			}
			if err != nil {
				return
			}
		}
	}()
	view := &term.StepView{
		Name: name, OnTTY: onTTY, Downloads: term.NewDownloads(cache), Tick: s.tick,
		Out: s.Out, Root: os.Getpid(), ProcessTree: term.ProcessTree,
	}
	view.Run(lines)
	r.Close()
	code := <-status
	if code == 0 {
		s.recordStep(name, "ok")
		return 0
	}
	s.recordStep(name, "failed")
	s.printf("Failed, exit status %d:\n", code)
	// brew's errors start "Error:"; without any, the end of the output says
	// why.
	all := strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
	var errorLines []string
	for _, l := range all {
		if strings.HasPrefix(l, "Error: ") {
			errorLines = append(errorLines, l)
		}
	}
	if len(errorLines) == 0 {
		errorLines = all[max(0, len(all)-5):]
		if len(errorLines) == 1 && errorLines[0] == "" {
			errorLines = nil
		}
	}
	for _, l := range errorLines {
		s.println(l)
	}
	if len(st.argv) > 0 && st.argv[0] == "brew" {
		for _, hint := range brewFailureHints(all, terminalApp) {
			s.println("")
			s.println(hint)
		}
	}
	return code
}

// The App Management pane of System Settings.
const appManagementSettings = "System Settings → Privacy & Security → App Management"

// A cask upgrade copies the installed app back into the Caskroom, then
// deletes it from /Applications; when the delete fails the copy stays, and
// each later upgrade refuses to overwrite it. Homebrew does not escape a
// quote in the path, so the match runs to the message's last one.
var leftoverAppCopy = regexp.MustCompile(`It seems there is already an App at '(.*/Caskroom/.*)'\.?$`)

var (
	applicationsPath = regexp.MustCompile(`(^|[\s'"])/Applications/`)
	refusal          = regexp.MustCompile(`Operation not permitted|Permission denied`)
)

// brewFailureHints returns what to do about each failure in a brew step's
// output it recognises. Unless the terminal has App Management, macOS
// refuses any process, root included, a change to another developer's app.
func brewFailureHints(output []string, terminal func() string) []string {
	refused := false
	var leftovers []string
	for _, l := range output {
		if m := leftoverAppCopy.FindStringSubmatch(l); m != nil && !slices.Contains(leftovers, m[1]) {
			leftovers = append(leftovers, m[1])
		}
		refused = refused || applicationsPath.MatchString(l) && refusal.MatchString(l)
	}
	var hints []string
	if refused {
		hints = append(hints, "macOS refused a change to an app in /Applications: give "+terminal()+
			" App Management ("+appManagementSettings+"), quit and reopen it, then try again.")
	}
	for _, copy := range leftovers {
		hints = append(hints, "A cask upgrade stopped partway and left a copy of the app at "+copy+
			". If the app in /Applications still opens, move the copy to the Trash (`mv "+shellQuote(copy)+
			" ~/.Trash/`), then try again; if the upgrade fails again, its new error says why.")
	}
	return hints
}

func logOrDiscard(f *os.File) io.Writer {
	if f == nil {
		return io.Discard
	}
	return f
}
