//go:build harness

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/spf13/cobra"

	"github.com/dbaggott/macelium/internal/app"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/runlock"
	"github.com/dbaggott/macelium/internal/term"
)

// The test build's hidden commands, which run one part of macelium on its
// own for the tests that watch what it draws on a terminal.
func init() {
	harnessCommands = func() []*cobra.Command {
		banner := &cobra.Command{
			Use: "__banner", Hidden: true,
			Run: func(cmd *cobra.Command, args []string) { term.Banner(os.Stdout, Version) },
		}
		var tick int
		var results bool
		step := &cobra.Command{
			Use: "__logged-step <name> <command>...", Hidden: true, Args: cobra.MinimumNArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				log := os.Getenv("HOME") + "/bootstrap.log"
				code, recorded := app.HarnessLoggedStep(args[0], log, time.Duration(tick)*time.Second, args[1:])
				if results {
					fmt.Fprintf(os.Stderr, "results: %s\n", recorded)
				}
				return status(code)
			},
		}
		step.Flags().IntVar(&tick, "tick", 5, "seconds between status updates")
		step.Flags().BoolVar(&results, "results", false, "print the recorded step")
		step.Flags().SetInterspersed(false)
		spinner := &cobra.Command{
			Use: "__with-spinner <label> <command>...", Hidden: true, Args: cobra.MinimumNArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				var code int
				term.WithSpinner(os.Stdout, args[0], func() {
					c := exec.Command(args[1], args[2:]...)
					c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
					code = run.Status(c.Run())
				})
				return status(code)
			},
		}
		spinner.Flags().SetInterspersed(false)
		installGuard := &cobra.Command{
			Use: "__install-guard <checkout>", Hidden: true, Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error { return app.HarnessInstallGuard(args[0]) },
		}
		bootstrap := &cobra.Command{
			Use: "__bootstrap <checkout>", Hidden: true, Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return status(app.HarnessSetUpFrom(Version, args[0]))
			},
		}
		// A stand-in for a run holding macelium's lock: it takes it as
		// <command>, says so, and holds it until <release> exists, which ends
		// it normally, or for a minute at most.
		holdLock := &cobra.Command{
			Use: "__hold-lock <command> <release>", Hidden: true, Args: cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := runlock.Take(os.Getenv("HOME"), args[0], func(runlock.Holder, bool) bool { return true }); err != nil {
					return err
				}
				fmt.Println("held")
				for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
					if _, err := os.Stat(args[1]); err == nil {
						return nil
					}
				}
				return exitCode(1)
			},
		}
		recordSync := &cobra.Command{
			Use: "__record-sync", Hidden: true, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error { return app.HarnessRecordSync() },
		}
		serveReleases := &cobra.Command{
			Use: "__serve-releases <folder> <URL file>", Hidden: true, Args: cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error { return app.HarnessServeReleases(args[0], args[1]) },
		}
		return []*cobra.Command{banner, step, spinner, installGuard, bootstrap, holdLock, recordSync, serveReleases}
	}
}
