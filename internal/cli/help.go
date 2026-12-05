package cli

import (
	"fmt"
	"io"
)

// commands is the commands macelium --help lists, in its order.
var commands = []string{"setup", "plan", "apply", "help"}

// synopsis returns a command's synopsis, the arguments after `macelium`, or
// "" when there is no such command; "" names macelium itself.
func synopsis(command string) string {
	switch command {
	case "":
		return "<command> [<options>]"
	case "setup":
		return "setup [<owner>/<repo>|<git URL>] [<path>]"
	case "plan":
		return "plan [--notify]"
	case "apply":
		return "apply"
	case "help":
		return "help [<command>]"
	}
	return ""
}

var helpText = map[string]string{
	"": `Keep this Mac in line with a state repo: a chezmoi source with macelium.conf
at its root, listing its packages, runtimes, files and macOS settings.

Commands:
  setup      Find or create the state repo, and set this Mac up from it
  plan       Show how this Mac differs from the state repo
  apply      Bring this Mac in line with the state repo
  help       Show the help for macelium or one of its commands

Options:
  -h, --help     Show this help
  -V, --version  Print macelium's version

Run ` + "`macelium <command> --help`" + ` for a command's options.
`,
	"setup": `Set this Mac up from its state repo. With no arguments it guides you. It
looks on this Mac first: when this Mac is set up from a state repo already,
it offers to set it up again from there, and otherwise it offers a clone of
a state repo in the current directory or directly in ~/Developer, ~/git,
~/src, ~/code, ~/Projects or your home directory. Failing those, it finds the
state repo on GitHub, as <you>/macelium-state, or on another git host, and
clones it, or, when there is none, captures this Mac into a new one, scans it
for secrets with gitleaks, and pushes it once you say to. Then it sets this
Mac up from it, which can run again at any point. Running setup again goes on
from where it stopped. It needs a terminal.

<owner>/<repo> or <git URL> names the state repo, and <path> where its clone
is or goes. Without <path>, it is a clone of that repo in one of the
directories above, else the repo's name in the first of ~/Developer, ~/git,
~/src, ~/code and ~/Projects this Mac has, else in your home directory.

Options:
  -h, --help  Show this help
`,
	"plan": `Show how this Mac differs from the state repo, changing nothing on it but a
git fetch in the checkout and a brew update. Exits 0 when nothing differs,
2 when anything but an available upgrade does, and 1 when a check failed.

Options:
  --notify    Print one log line, without the brew update, and post a macOS
              notification when the exit status is not 0
  -h, --help  Show this help
`,
	"apply": `Show the plan, ask, then bring this Mac in line with the state repo: chezmoi
apply, brew bundle, mise install, the macOS settings and the apps hooks. It
never removes anything. It needs a terminal.

Options:
  -h, --help  Show this help
`,
	"help": `Show the help for macelium, or for <command>.

Options:
  -h, --help  Show this help
`,
}

// printHelp prints a command's help, or macelium's for "".
func printHelp(w io.Writer, command string) {
	fmt.Fprintf(w, "Usage: macelium %s\n\n%s", synopsis(command), helpText[command])
}
