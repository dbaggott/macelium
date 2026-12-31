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
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// The output lines of a logged step the terminal shows: Homebrew's
// progress.
var shownLine = regexp.MustCompile(`^(Tapping|Installing|Upgrading|Reinstalling) |has failed!$`)

// step is a logged step's command: a program and its arguments, with what
// it reads on stdin when not the terminal's.
type step struct {
	argv  []string
	stdin io.Reader
}

func command(argv ...string) step { return step{argv: argv} }

func (st step) String() string {
	return strings.Join(st.argv, " ")
}

// inProgress is the step named name as the run's record has it while it runs:
// Homebrew's and mise's by their command and the packages they were given,
// brewfile being what brew bundle reads, and any other by its name.
func (st step) inProgress(name, brewfile string) history.Step {
	switch {
	case st.argv[0] == "brew" && len(st.argv) > 1:
		return history.Step{Name: "brew " + st.argv[1], Packages: brew.GivenPackages(st.argv, brewfile)}
	case st.argv[0] == "mise":
		if i := slices.Index(st.argv, "install"); i > 0 {
			return history.Step{Name: "mise install", Packages: st.argv[i+1:]}
		}
	}
	return history.Step{Name: name}
}

func (r *Run) recordStep(name, result string) {
	r.stepResults = append(r.stepResults, stepResult{name: name, result: result})
}

// recordFailure records a step that failed, for why.
func (r *Run) recordFailure(name, why string) {
	r.stepResults = append(r.stepResults, stepResult{name, "failed", why})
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

// record appends what resolve asked and was told, and how it ended, to the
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

// recordEnd records how resolve ended, as line and the lines after it, with
// the logged steps that failed.
func (r *Run) recordEnd(line string, more ...string) {
	if why, ok := strings.CutPrefix(line, "Stopped: "); ok {
		r.stopped = why
	}
	lines := append([]string{line}, more...)
	for _, res := range r.stepResults {
		if res.result == "failed" {
			lines = append(lines, "Failed step: "+res.name)
		}
	}
	r.record(lines...)
}

// itemRef names an item in the log: its component and key.
func itemRef(item component.Item) string {
	return item.Component + " " + item.Key
}

// runLoggedStep runs a step with its output in the log, showing only
// Homebrew's progress lines and the step's status (term.StepView), records
// the step, and returns its exit status.
func (r *Run) runLoggedStep(name string, st step) int {
	status, _ := r.runStepOutput(name, st)
	return status
}

// runStepOutput is runLoggedStep, also returning the step's output.
func (r *Run) runStepOutput(name string, st step) (int, string) {
	status, output, why := r.runStep(name, st)
	if status == 0 {
		r.recordStep(name, "ok")
	} else {
		r.recordFailure(name, why)
	}
	return status, output
}

// runStep runs a logged step as runLoggedStep does, recording nothing, and
// returns its exit status, its output, and why it failed.
func (r *Run) runStep(name string, st step) (status int, text, why string) {
	r.ui().Step(fmt.Sprintf("%s (output in %s)", name, r.stepLog))
	log := r.openStepLog()
	if log != nil {
		defer log.Close()
		fmt.Fprintf(log, "\n"+ui.StepMark+"%s %s\n", timestamp(), st)
	}
	onTTY := false
	if f := r.outFile(); f != nil && term.IsTerminal(f) {
		onTTY = true
	}
	cache, brewfile := "", ""
	if len(st.argv) > 0 && st.argv[0] == "brew" {
		cache, _ = run.Output("brew", "--cache")
		if st.stdin != nil {
			read, err := io.ReadAll(st.stdin)
			if err != nil {
				r.printf("Failed: %v\n", err)
				return 1, "", err.Error()
			}
			brewfile, st.stdin = string(read), bytes.NewReader(read)
		}
	}

	pr, pw, err := os.Pipe()
	if err != nil {
		r.printf("Failed: %v\n", err)
		return 1, "", err.Error()
	}
	ended := make(chan int, 1)
	cmd := run.Command(st.argv[0], st.argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, pw, pw
	if st.stdin != nil {
		cmd.Stdin = st.stdin
	}
	// Read before the command can change it.
	mode := term.ReadMode()
	r.history.StartStep(st.inProgress(name, brewfile))
	err = cmd.Start()
	pw.Close()
	if err != nil {
		r.history.EndStep()
		code := 1
		if errors.Is(err, exec.ErrNotFound) {
			code = 127
		}
		fmt.Fprintf(io.MultiWriter(logOrDiscard(log), r.Out), "%s: %v\n", st.argv[0], err)
		pr.Close()
		r.printf("Failed, exit status %d:\n", code)
		return code, "", err.Error()
	}
	go func() { ended <- run.Status(cmd.Wait()) }()

	var output bytes.Buffer
	lines := make(chan string)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(pr)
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
		Name: name, OnTTY: onTTY, Downloads: term.NewDownloads(cache), Tick: r.tick,
		Out: r.Out, Root: os.Getpid(), ProcessTree: term.ProcessTree,
		Asking: mode.Asking,
	}
	if len(st.argv) > 0 && st.argv[0] == "brew" {
		view.EndStopped = term.EndGroup
	}
	view.Run(lines)
	pr.Close()
	code := <-ended
	r.history.EndStep()
	formulae, casks := brew.StepPackages(st.argv, brewfile, output.String(), code)
	r.showCaveats(log, formulae, casks)
	if code == 0 {
		return 0, output.String(), ""
	}
	r.printf("Failed, exit status %d:\n", code)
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
		r.println(l)
	}
	if len(st.argv) > 0 && st.argv[0] == "brew" {
		for _, hint := range brewFailureHints(all, view.Ended, terminalApp) {
			r.println("")
			r.println(hint)
		}
	}
	why = fmt.Sprintf("it exited %d", code)
	if len(errorLines) > 0 {
		why = strings.TrimPrefix(errorLines[0], "Error: ")
	}
	return code, output.String(), why
}

// showCaveats prints the caveats brew info gives for formulae and casks, on
// the terminal and in log, the step log. A package brew info cannot read
// leaves the others' caveats shown, its errors in log and a warning.
// HOMEBREW_NO_ANALYTICS keeps brew info from fetching each package's install
// counts over the network.
func (r *Run) showCaveats(log *os.File, formulae, casks []string) {
	out := io.MultiWriter(logOrDiscard(log), r.Out)
	for _, kind := range []struct {
		flag  string
		names []string
	}{{"--formula", formulae}, {"--cask", casks}} {
		if len(kind.names) == 0 {
			continue
		}
		cmd := run.Command("brew", append([]string{"info", kind.flag}, kind.names...)...)
		cmd.Env = append(cmd.Environ(), "HOMEBREW_NO_ANALYTICS=1")
		var info, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &info, &errs
		if run.Status(cmd.Run()) != 0 {
			_, _ = logOrDiscard(log).Write(errs.Bytes())
			r.warn("macelium couldn't read the caveats of everything Homebrew installed; brew info's errors are in " + r.stepLog)
		}
		for _, c := range brew.Caveats(info.String()) {
			fmt.Fprintf(out, "Caveats for %s:\n", c.Name)
			for _, line := range c.Text {
				fmt.Fprintln(out, strings.TrimRight("  "+line, " "))
			}
		}
	}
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
// output it recognises, and about ended, the programs macelium ended because
// Homebrew left them stopped on a question. Unless the terminal has App Management, macOS
// refuses any process, root included, a change to another developer's app.
func brewFailureHints(output, ended []string, terminal func() string) []string {
	refused := false
	var leftovers []string
	for _, l := range output {
		if m := leftoverAppCopy.FindStringSubmatch(l); m != nil && !slices.Contains(leftovers, m[1]) {
			leftovers = append(leftovers, m[1])
		}
		refused = refused || applicationsPath.MatchString(l) && refusal.MatchString(l)
	}
	var hints []string
	if len(ended) > 0 {
		hint := strings.Join(ended, " and ") + " needed an answer from you, and Homebrew doesn't let the programs it runs ask, so macelium ended what was stuck."
		if slices.Contains(ended, "ssh") {
			hint += " Connect to the same host once with ssh, to accept it and to see what it asks, load a key that has a passphrase with ssh-add, then try again."
		}
		hints = append(hints, hint)
	}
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
