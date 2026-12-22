package app

import (
	"fmt"
	"io"

	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/shellenv"
)

// TakeLoginEnvironment gives a scheduled check started with no terminal, as
// the background service starts it, the environment the user's login shell
// ends with, so that it and the tools it runs see the settings `diff` sees in
// a terminal. When that can't be read, it keeps the environment it was
// started with and writes a line to w, the drift log, saying why.
func TakeLoginEnvironment(w io.Writer) {
	if interactive() {
		return
	}
	env, err := shellenv.Read(platform.Current().AccountShell)
	if err != nil {
		fmt.Fprintln(w, timestamp()+" shell_env=error shell_env_error="+shellQuote(run.OneLine(err.Error())))
		return
	}
	shellenv.Replace(env)
}
