package driftcheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// These run the real shells, each on a terminal of its own, with what Restore
// installs.

const (
	prompt = "READY> "
	line   = "macelium: this machine has drifted from state. 2 files differ. Run `macelium resolve`."
	rcs    = "PS1='" + prompt + "'\nunset HISTFILE\n"
)

// waitFor is how long a shell has to write what a test waits for.
const waitFor = 20 * time.Second

// kinds are the ways to start each shell for a terminal.
var kinds = map[string][]string{
	"zsh":        {"zsh", "-i"},
	"bash":       {"bash", "-i"},
	"bash login": {"bash", "-l", "-i"},
	"fish":       {"fish", "-i"},
}

// needs skips the test without the shell, but in CI, which installs each.
func needs(t *testing.T, shell string) {
	t.Helper()
	if _, err := exec.LookPath(shell); err == nil {
		return
	}
	if os.Getenv("CI") != "" {
		t.Fatalf("CI has no %s", shell)
	}
	t.Skipf("needs %s", shell)
}

// shellsHome is a home folder with a startup file for each shell, the message
// installed, and a macelium that takes a while to check, then says so in ran.
func shellsHome(t *testing.T) *component.Env {
	t.Helper()
	c, env := machine(t, "/bin/zsh", map[string]string{
		// Ubuntu's own zshrc otherwise asks about folders others can write to.
		".zshenv": "skip_global_compinit=1\n",
		".zshrc":  rcs, ".bashrc": rcs, ".profile": rcs,
		".config/fish/config.fish": "set -g fish_greeting\nset -g fish_history ''\nfunction fish_prompt; echo -n '" + prompt + "'; end\n",
		// Without its folder, the first here or in newer versions the second, fish
		// starts a program that fills it from the man pages, and can outlive fish.
		".local/share/fish/generated_completions/.keep": "",
		".cache/fish/generated_completions/.keep":       "",
	})
	restore(t, c, env)
	macelium := filepath.Join(env.Home, places.Command)
	componenttest.Write(t, macelium, "#!/bin/sh\necho noise\nsleep 2\n(: </dev/tty) 2>/dev/null && set -- \"$*\" on a terminal\necho \"$*\" >>\"$HOME/ran\"\n")
	if err := os.Chmod(macelium, 0o755); err != nil {
		t.Fatal(err)
	}
	return env
}

func leave(t *testing.T, env *component.Env, line string, overdue time.Duration) {
	t.Helper()
	if err := (Message{Line: line, Overdue: time.Now().Add(overdue)}).Write(env.StateDir); err != nil {
		t.Fatal(err)
	}
}

func ran(env *component.Env) string {
	data, _ := os.ReadFile(filepath.Join(env.Home, "ran"))
	return string(data)
}

// terminal is a shell on a terminal of its own.
type terminal struct {
	t      *testing.T
	master *os.File
	cmd    *exec.Cmd
	mu     sync.Mutex
	shown  string
	ended  chan struct{}
	seen   int
}

func start(t *testing.T, argv ...string) *terminal {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 200}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	// None of this machine's own, such as an XDG_CONFIG_HOME for fish to read.
	cmd.Env = []string{"TERM=xterm", "LANG=C.UTF-8", "HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH")}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &terminal{t: t, master: master, cmd: cmd, ended: make(chan struct{})}
	go s.read()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
	})
	return s
}

func (s *terminal) read() {
	defer close(s.ended)
	buf := make([]byte, 4096)
	for {
		n, err := s.master.Read(buf)
		s.mu.Lock()
		s.shown += string(buf[:n])
		s.mu.Unlock()
		// fish asks what the terminal is, and waits for the answer.
		if got := string(buf[:n]); strings.Contains(got, "\x1b[c") || strings.Contains(got, "\x1b[0c") {
			_, _ = s.master.WriteString("\x1b[?62c")
		}
		if err != nil {
			return
		}
	}
}

func (s *terminal) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown
}

// await waits for the terminal to show want after what it last waited for.
func (s *terminal) await(want string) {
	s.t.Helper()
	for deadline := time.Now().Add(waitFor); ; time.Sleep(20 * time.Millisecond) {
		shown := s.text()
		if i := strings.Index(shown[s.seen:], want); i >= 0 {
			s.seen += i + len(want)
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("the terminal never showed %q:\n%q", want, shown)
		}
	}
}

// enter enters a command, and waits for its output, a word the command as typed
// doesn't hold.
func (s *terminal) enter(command, output string) {
	s.t.Helper()
	_, _ = s.master.WriteString(command + "\r")
	s.await(output)
}

func (s *terminal) printed(want int) {
	s.t.Helper()
	if got := strings.Count(s.text(), "macelium: "); got != want {
		s.t.Errorf("printed %d times, want %d:\n%q", got, want, s.text())
	}
}

func eachKind(t *testing.T, test func(t *testing.T, env *component.Env, argv []string)) {
	for name, argv := range kinds {
		t.Run(name, func(t *testing.T) {
			needs(t, argv[0])
			test(t, shellsHome(t), argv)
		})
	}
}

func TestATerminalPrintsTheLineOnceAndSoDoesAShellInside(t *testing.T) {
	eachKind(t, func(t *testing.T, env *component.Env, argv []string) {
		leave(t, env, line, time.Hour)
		s := start(t, argv...)
		s.await(line)
		s.await(prompt)
		s.enter("echo a''b", "ab")
		s.await(prompt)
		s.printed(1)
		s.enter(strings.Join(argv, " "), line)
		s.await(prompt)
		s.enter("echo c''d", "cd")
		s.printed(2)
		if ran(env) != "" {
			t.Error("started a check that isn't overdue")
		}
	})
}

func TestATerminalPrintsNothingWhenNothingDiffers(t *testing.T) {
	eachKind(t, func(t *testing.T, env *component.Env, argv []string) {
		leave(t, env, "", time.Hour)
		s := start(t, argv...)
		s.await(prompt)
		s.enter("echo a''b", "ab")
		s.printed(0)
	})
}

// With an empty PATH, a program started would say it is not found. fish starts
// some of its own, and names the function a missing one was called from.
func TestATerminalWithARecentResultStartsNoProgram(t *testing.T) {
	eachKind(t, func(t *testing.T, env *component.Env, argv []string) {
		leave(t, env, line, time.Hour)
		for _, rel := range []string{".zshrc", ".bashrc", ".profile"} {
			componenttest.Write(t, filepath.Join(env.Home, rel), "PATH=\n"+text(t, env, rel))
		}
		componenttest.Write(t, filepath.Join(env.Home, ".config/fish/conf.d/a.fish"), "set -gx PATH\n")
		s := start(t, argv...)
		s.await(line)
		s.await(prompt)
		s.enter("echo a''b", "ab")
		shown := s.text()
		started := strings.Contains(shown, "not found") || strings.Contains(shown, "No such file")
		if argv[0] == "fish" {
			started = strings.Contains(shown, "_macelium_drift")
		}
		if started {
			t.Errorf("started a program:\n%q", shown)
		}
	})
}

func TestAnOverdueCheckIsStartedOnceAndNotWaitedFor(t *testing.T) {
	eachKind(t, func(t *testing.T, env *component.Env, argv []string) {
		for when, result := range map[string]string{
			"overdue": "1000000000\n" + line + "\n",
			"no file": "",
			"garbage": "$(touch \"$HOME/sourced\")\nmacelium: junk\n",
		} {
			_ = os.Remove(filepath.Join(env.Home, "ran"))
			_ = os.Remove(messageFile(env.StateDir))
			if result != "" {
				componenttest.Write(t, messageFile(env.StateDir), result)
			}
			s := start(t, argv...)
			s.await(prompt)
			s.enter("echo a''b", "ab")
			if ran(env) != "" {
				t.Errorf("%s: the prompt waited for the check", when)
			}
			want := 0
			if when == "overdue" {
				want = 1
			}
			s.printed(want)
			for deadline := time.Now().Add(waitFor); ran(env) == "" && time.Now().Before(deadline); {
				time.Sleep(50 * time.Millisecond)
			}
			s.enter("echo c''d", "cd")
			if got := ran(env); got != "scheduled-check\n" {
				t.Errorf("%s: ran %q", when, got)
			}
			if shown := s.text(); strings.Contains(shown, "noise") {
				t.Errorf("%s: the check wrote to the terminal:\n%q", when, shown)
			}
			if _, err := os.Stat(filepath.Join(env.Home, "sourced")); err == nil {
				t.Errorf("%s: the result was run", when)
			}
		}
	})
}

func TestAShellThatIsNotForATerminalPrintsNothing(t *testing.T) {
	needs(t, "zsh")
	needs(t, "fish")
	env := shellsHome(t)
	leave(t, env, line, -time.Hour)
	for _, argv := range [][]string{
		{"bash", "-c", "echo done"}, {"bash", "-l", "-c", "echo done"}, {"sh", "-l", "-c", "echo done"},
		{"zsh", "-c", "echo done"}, {"zsh", "-l", "-c", "echo done"}, {"fish", "-c", "echo done"}, {"fish", "-l", "-c", "echo done"},
	} {
		s := start(t, argv...)
		s.await("done")
		<-s.ended
		if got := strings.TrimSpace(s.text()); got != "done" {
			t.Errorf("%q printed %q", argv, got)
		}
	}
	// It reads ~/.profile, which loads bash's.
	s := start(t, "sh", "-l")
	s.await(prompt)
	s.enter("echo a''b", "ab")
	s.printed(0)
	time.Sleep(3 * time.Second)
	if got := ran(env); got != "" {
		t.Errorf("started %q", got)
	}
}

func TestBashKeepsThePromptCommandItHad(t *testing.T) {
	for name, had := range map[string]string{
		"a string": `PROMPT_COMMAND='echo "had $?"'`,
		"an array": `PROMPT_COMMAND=('echo "had $?"' 'echo second')`,
	} {
		env := shellsHome(t)
		leave(t, env, line, time.Hour)
		componenttest.Write(t, filepath.Join(env.Home, ".bashrc"), had+"\n"+text(t, env, ".bashrc"))
		s := start(t, "bash", "-i")
		s.await(line)
		s.await("had 0")
		s.await(prompt)
		s.enter("(exit 7)", "had 7")
		if name == "an array" {
			s.await("second")
		}
		s.await(prompt)
		s.enter(`declare -p PROMPT_COMMAND; echo a''b`, "ab")
		shown := s.text()
		if i := strings.LastIndex(shown, "declare -"); i >= 0 && strings.Contains(shown[i:], "_macelium") {
			t.Errorf("%s: left itself in it:\n%q", name, shown)
		}
		s.printed(1)
	}
}
