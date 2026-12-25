// Package cli is macelium's command line: its commands, their arguments,
// the help, and the usage errors.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dbaggott/macelium/internal/app"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/wording"
)

// Version is macelium's version, set at build time.
var Version = "dev"

// harnessCommands returns the test build's hidden commands.
var harnessCommands func() []*cobra.Command

// usageError is what is wrong with a command's arguments.
type usageError struct {
	command string
	msg     string
}

// Error leaves out the credentials of a URL among the arguments it names.
func (e *usageError) Error() string { return run.HideCredentials(e.msg) }

func unexpected(command, arg string) error {
	if strings.HasPrefix(arg, "-") {
		return &usageError{command, "unknown option '" + arg + "'"}
	}
	return &usageError{command, "unexpected argument '" + arg + "'"}
}

// exitCode carries a command's exit status out of cobra.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func status(code int) error {
	if code == 0 {
		return nil
	}
	return exitCode(code)
}

// maxArgs refuses more than n arguments, naming the first extra one.
func maxArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return unexpected(name(cmd), args[n])
		}
		return nil
	}
}

func session(cmd *cobra.Command) *app.Session {
	return app.NewSession(name(cmd), Version)
}

// locks reports whether a command run with args fetches or writes, and so
// takes macelium's lock (app.LockRun).
type locks func(args []string) bool

func always([]string) bool { return true }
func never([]string) bool  { return false }

// gated is the RunE of a command that reads or writes this Mac's own files,
// which runs it with args only once it has passed the gate (app.Gate). An
// upgrade the gate offers runs the command line again as typed: cobra drops a
// `--` from args, which os.Args keeps.
func gated(lock locks, run func(s *app.Session, args []string) int) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		s := session(cmd)
		if code, stop := s.Gate(lock(args), os.Args[1:]); stop {
			return status(code)
		}
		return status(run(s, args))
	}
}

// name returns the command's name after `macelium`, as its help and usage
// name it: "" for macelium itself.
func name(cmd *cobra.Command) string {
	return strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), "macelium"), " ")
}

// newRoot returns macelium's command tree.
func newRoot() *cobra.Command {
	var version bool
	root := &cobra.Command{
		Use:           "macelium",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			if version {
				return unexpected("", args[0])
			}
			return &usageError{"", "unknown command '" + args[0] + "'"}
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if version {
				fmt.Println("macelium " + Version)
				return nil
			}
			printHelp(os.Stderr, "")
			return exitCode(1)
		},
		CompletionOptions: cobra.CompletionOptions{HiddenDefaultCmd: true},
	}
	root.Flags().BoolVarP(&version, "version", "V", false, "Print macelium's version")
	root.Flags().SortFlags = false

	setup := &cobra.Command{
		Use: "setup", Short: wording.Fill("Find or create the state repo, and set this {machine} up from it"),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 2 {
				return unexpected("setup", args[2])
			}
			if len(args) > 0 && !app.NamesStateRepo(args[0]) {
				return &usageError{"setup", "the state repo given is neither <owner>/<repo> nor a git URL"}
			}
			return nil
		},
		RunE: gated(always, func(s *app.Session, args []string) int { return s.Setup(args) }),
	}

	// scheduledCheck runs the service's check, which no one watches: it
	// reports this Mac's contract in its log line and notification, so the
	// contract does not gate it. It takes the login shell's environment
	// before anything reads the environment.
	scheduledCheck := func(now bool) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, _ []string) error {
			app.TakeLoginEnvironment(os.Stderr)
			setOwnEnvironment()
			s := session(cmd)
			if code, stop := s.LockRun(); stop {
				return status(code)
			}
			return status(s.ScheduledCheck(now))
		}
	}

	var notify bool
	diff := &cobra.Command{
		Use: "diff", Short: wording.Fill("Show how this {machine} differs from the state repo"), Args: maxArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			if notify {
				return scheduledCheck(false)(cmd, args)
			}
			return gated(always, func(s *app.Session, _ []string) int { return s.Diff() })(cmd, args)
		},
	}
	// The service's command before scheduled-check, which the launchd plist
	// that brew services wrote keeps running until the service is restarted.
	diff.Flags().BoolVar(&notify, "notify", false, "Run the scheduled check")
	_ = diff.Flags().MarkHidden("notify")

	var now bool
	scheduled := &cobra.Command{
		Use: "scheduled-check", Short: "Run the service's drift check", Args: maxArgs(0), Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error { return scheduledCheck(now)(cmd, args) },
	}
	scheduled.Flags().BoolVar(&now, "now", false, "Check whether or not one is due, without moving the schedule")

	resolve := &cobra.Command{
		Use: "resolve", Short: wording.Fill("Resolve differences between this {machine} and the state repo"), Args: maxArgs(0),
		RunE: gated(always, func(s *app.Session, _ []string) int { return s.Resolve() }),
	}

	config := &cobra.Command{
		Use: "config", Short: "Show or change macelium's settings",
		Args: func(cmd *cobra.Command, args []string) error {
			switch {
			case len(args) == 0:
				return nil
			case app.IsSetting(args[0]):
				return &usageError{"config", "'" + args[0] + "' is a setting: run `macelium config get " + args[0] +
					"` to see it, or `macelium config set " + args[0] + " <value>` to change it"}
			}
			return &usageError{"config", "unknown command '" + args[0] + "'"}
		},
		RunE: gated(never, func(s *app.Session, _ []string) int { return s.ConfigList() }),
	}
	// settingArgs completes a command's first n arguments: a setting, then
	// the first word of its value.
	settingArgs := func(n int) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			var offered []string
			if len(args) < n {
				for _, w := range app.SettingCompletions(args) {
					if strings.HasPrefix(w, toComplete) {
						offered = append(offered, w)
					}
				}
			}
			return offered, cobra.ShellCompDirectiveNoFileComp
		}
	}
	// The command, which knows macelium.conf's declarations, says why a
	// setting it is given is not one.
	needSetting := func(command string) error {
		return &usageError{command, "no setting given. The settings are: " + strings.Join(app.SettingKeys(), ", ")}
	}
	get := &cobra.Command{
		Use: "get", Short: "Show a setting, and where its value comes from",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return needSetting("config get")
			}
			return maxArgs(1)(cmd, args)
		},
		ValidArgsFunction: settingArgs(1),
		RunE:              gated(never, func(s *app.Session, args []string) int { return s.ConfigGet(args[0]) }),
	}
	var setInStateRepo, unsetInStateRepo bool
	set := &cobra.Command{
		Use: "set", Short: wording.Fill("Set a setting on this {machine}, or in the state repo"),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return needSetting("config set")
			}
			return nil
		},
		ValidArgsFunction: settingArgs(2),
		RunE: gated(always, func(s *app.Session, args []string) int {
			return s.ConfigSet(args[0], strings.Join(args[1:], " "), setInStateRepo)
		}),
	}
	set.Flags().BoolVar(&setInStateRepo, "state-repo", false, "Set it in the state repo's macelium.conf")
	unset := &cobra.Command{
		Use: "unset", Short: wording.Fill("Remove a setting from this {machine}, or from the state repo"),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return needSetting("config unset")
			}
			return maxArgs(1)(cmd, args)
		},
		ValidArgsFunction: settingArgs(1),
		RunE: gated(always, func(s *app.Session, args []string) int {
			return s.ConfigUnset(args[0], unsetInStateRepo)
		}),
	}
	unset.Flags().BoolVar(&unsetInStateRepo, "state-repo", false, "Remove it from the state repo's macelium.conf")
	ignored := &cobra.Command{
		Use: "ignored", Short: wording.Fill("List what this {machine} ignores, and stop ignoring some of it"), Args: maxArgs(0),
		RunE: gated(always, func(s *app.Session, _ []string) int { return s.ConfigIgnored() }),
	}
	catalog := &cobra.Command{
		Use: "catalog", Short: "List the files macelium looks for, and change them",
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			switch {
			case len(args) == 0:
				var offered []string
				for _, w := range []string{"add", "os", "remove"} {
					if strings.HasPrefix(w, toComplete) {
						offered = append(offered, w)
					}
				}
				return offered, cobra.ShellCompDirectiveNoFileComp
			case len(args) == 1 && (args[0] == "add" || args[0] == "os"):
				return nil, cobra.ShellCompDirectiveDefault
			case len(args) == 1 && args[0] == "remove":
				return session(cmd).CatalogEntries(toComplete), cobra.ShellCompDirectiveNoFileComp
			case len(args) == 2 && args[0] == "os":
				var offered []string
				for _, w := range []string{"macos", "linux", "both"} {
					if strings.HasPrefix(w, toComplete) {
						offered = append(offered, w)
					}
				}
				return offered, cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		// The listing, with no arguments, changes nothing; the rest do.
		RunE: gated(func(args []string) bool { return len(args) > 0 },
			func(s *app.Session, args []string) int { return s.ConfigCatalog(args) }),
	}
	config.AddCommand(get, set, unset, ignored, catalog)

	// A path is completed from the history's record, or else as a file.
	recorded := func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		if paths := session(cmd).RecordedPaths(toComplete); len(paths) > 0 {
			return paths, cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveDefault
	}

	history := &cobra.Command{
		Use: "history", Short: "See what macelium changed in your home folder, and put it back",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return &usageError{"history", "unknown command '" + args[0] + "'"}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if !app.Interactive() {
				printHelp(os.Stdout, "history")
				return nil
			}
			return gated(always, func(s *app.Session, _ []string) int { return s.Browse() })(cmd, args)
		},
	}
	local := &cobra.Command{
		Use: "local", Short: "List what macelium changed in your home folder", Args: maxArgs(1),
		ValidArgsFunction: recorded,
		RunE:              gated(never, func(s *app.Session, args []string) int { return s.History(args) }),
	}
	restore := &cobra.Command{
		Use: "restore", Short: "Put back a file macelium changed",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return &usageError{"history restore", "no path given"}
			}
			return maxArgs(2)(cmd, args)
		},
		ValidArgsFunction: recorded,
		RunE:              gated(always, func(s *app.Session, args []string) int { return s.Restore(args) }),
	}
	var forgetAll, forgetYes bool
	forget := &cobra.Command{
		Use: "forget", Short: "Delete copies of files macelium changed, such as those with secrets",
		Args: func(cmd *cobra.Command, args []string) error {
			switch {
			case forgetAll && len(args) > 0:
				return unexpected("history forget", args[0])
			case forgetYes && !forgetAll && len(args) == 0:
				return &usageError{"history forget", "--yes needs a path or --all"}
			}
			return maxArgs(2)(cmd, args)
		},
		ValidArgsFunction: recorded,
		RunE:              gated(always, func(s *app.Session, args []string) int { return s.Forget(args, forgetAll, forgetYes) }),
	}
	forget.Flags().BoolVar(&forgetAll, "all", false, "Delete every copy")
	forget.Flags().BoolVar(&forgetYes, "yes", false, "Delete without asking")
	history.AddCommand(local, restore, forget)

	help := &cobra.Command{
		Use: "help", Short: "Show the help for macelium or one of its commands",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 2 {
				return unexpected("help", args[2])
			}
			if len(args) > 0 && synopsis(strings.Join(args, " ")) == "" {
				return &usageError{"help", "unknown command '" + strings.Join(args, " ") + "'"}
			}
			return nil
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			var offered []string
			for _, c := range commands[strings.Join(args, " ")] {
				if strings.HasPrefix(c, toComplete) {
					offered = append(offered, c)
				}
			}
			return offered, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			printHelp(os.Stdout, strings.Join(args, " "))
			return nil
		},
	}

	// What the guard's hooks run.
	guardScan := &cobra.Command{
		Use: "guard-scan <tree> staged | guard-scan <tree> pushed <commit> <remote>", Hidden: true, Args: cobra.RangeArgs(2, 4),
		RunE: func(cmd *cobra.Command, args []string) error {
			return status(guard.Scan(os.Stderr, args[0], args[1:]))
		},
	}

	for _, c := range []*cobra.Command{setup, diff, resolve, scheduled} {
		if c.ValidArgsFunction == nil {
			c.ValidArgsFunction = filesFor(c)
		}
	}
	root.AddCommand(setup, diff, resolve, config, history, help, scheduled, guardScan)
	if harnessCommands != nil {
		root.AddCommand(harnessCommands()...)
	}
	root.SetHelpCommand(help)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) { printHelp(os.Stdout, name(cmd)) })
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		name := name(cmd)
		msg := err.Error()
		switch {
		case strings.HasPrefix(msg, "unknown flag: "):
			return &usageError{name, "unknown option '" + strings.TrimPrefix(msg, "unknown flag: ") + "'"}
		case strings.HasPrefix(msg, "unknown shorthand flag: "):
			// "unknown shorthand flag: 'x' in -x"
			if i := strings.LastIndex(msg, " in "); i >= 0 {
				return &usageError{name, "unknown option '" + msg[i+4:] + "'"}
			}
		}
		return &usageError{name, msg}
	})
	return root
}

// filesFor completes a command's arguments as paths where it takes them:
// setup's second.
func filesFor(c *cobra.Command) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if c.Name() == "setup" && len(args) == 1 {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
}

// Execute runs macelium with the process's arguments, and returns its exit
// status.
func Execute() int {
	setOwnEnvironment()
	return execute(newRoot(), os.Args[1:], os.Stderr)
}

// setOwnEnvironment sets what macelium needs in the environment of the tools
// it runs, whatever the user's environment says.
func setOwnEnvironment() {
	// brew bundle runs brew update first unless this is set, which in resolve
	// would upgrade past what the diff showed; diff runs brew update itself.
	os.Setenv("HOMEBREW_NO_AUTO_UPDATE", "1")
}

func execute(root *cobra.Command, args []string, stderr io.Writer) int {
	root.SetArgs(args)
	// The help is the only thing -h prints, whatever follows it.
	if len(args) >= 2 && (args[0] == "-h" || args[0] == "--help") {
		return usage(stderr, unexpected("", args[1]).(*usageError))
	}
	err := root.Execute()
	var code exitCode
	var ue *usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &code):
		return int(code)
	case errors.As(err, &ue):
		return usage(stderr, ue)
	}
	fmt.Fprintf(stderr, "macelium: %v\n", err)
	return 1
}

// usage prints what is wrong with the arguments, with the command's
// synopsis, and returns 1.
func usage(w io.Writer, e *usageError) int {
	name, run := "macelium", "macelium "
	if e.command != "" {
		name += " " + e.command
		run += e.command + " "
	}
	fmt.Fprintf(w, "%s: %s\n", name, e.Error())
	fmt.Fprintf(w, "Usage: macelium %s\n", synopsis(e.command))
	fmt.Fprintf(w, "Run `%s--help` for more.\n", run)
	return 1
}
