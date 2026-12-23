//go:build harness

package app

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/platform"
	releases "github.com/dbaggott/macelium/internal/release"
	"github.com/dbaggott/macelium/internal/shellenv"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/wording"
)

// The test build's stand-in for setting this Mac up from the checkout setup
// found, with
// MACELIUM_HARNESS_STUB_SETUP set: it records its call, and whether stdin is a
// terminal, in $STUB_LOG, and takes $STUB_MACELIUM_STATUS as its status.
func init() {
	if os.Getenv("MACELIUM_HARNESS_STUB_SETUP") == "" {
		return
	}
	// Unset, it is 0.
	stubStatus := func() (status int) {
		_, _ = fmt.Sscan(os.Getenv("STUB_MACELIUM_STATUS"), &status)
		return status
	}
	setUpFrom = func(u *setup) int {
		// As the phases it stands in for do nothing without a checkout.
		if u.from == nil {
			return u.finish()
		}
		stubLog(wording.Fill("Setting up this {machine} from ") + *u.from)
		return u.endHistory(stubStatus())
	}
}

// The test build runs as on MACELIUM_HARNESS_PLATFORM, a GOOS, when set.
func init() {
	if goos := os.Getenv("MACELIUM_HARNESS_PLATFORM"); goos != "" {
		platform.Use(goos)
	}
}

// The test build reads contracts up to MACELIUM_HARNESS_CONTRACT when set, as
// an older macelium does.
func init() {
	if known, err := strconv.Atoi(os.Getenv("MACELIUM_HARNESS_CONTRACT")); err == nil {
		KnownContract = known
	}
}

// The test build's app check timeout, MACELIUM_HARNESS_APP_CHECK_TIMEOUT
// when set, a duration as time.ParseDuration reads it.
func init() {
	if d, err := time.ParseDuration(os.Getenv("MACELIUM_HARNESS_APP_CHECK_TIMEOUT")); err == nil {
		apps.CheckTimeout = d
	}
}

// The test build's timeout for reading the login shell's environment,
// MACELIUM_HARNESS_SHELL_ENV_TIMEOUT when set, a duration as
// time.ParseDuration reads it.
func init() {
	if d, err := time.ParseDuration(os.Getenv("MACELIUM_HARNESS_SHELL_ENV_TIMEOUT")); err == nil {
		shellenv.Timeout = d
	}
}

// The test build's PAM file for Touch ID for sudo,
// MACELIUM_HARNESS_SUDO_LOCAL when set.
func init() {
	if path := os.Getenv("MACELIUM_HARNESS_SUDO_LOCAL"); path != "" {
		macos.SudoLocal = path
	}
}

// The test build's folder that casks install apps in,
// MACELIUM_HARNESS_APPLICATIONS when set.
func init() {
	if path := os.Getenv("MACELIUM_HARNESS_APPLICATIONS"); path != "" {
		brew.Applications = path
	}
}

// The test build is a release's to Tend with MACELIUM_HARNESS_TEND set.
func init() {
	if os.Getenv("MACELIUM_HARNESS_TEND") != "" {
		releaseBuild = func() bool { return true }
	}
}

// The test build reads macelium's releases at MACELIUM_HARNESS_RELEASES, a URL,
// when set.
func init() {
	if url := os.Getenv("MACELIUM_HARNESS_RELEASES"); url != "" {
		releases.URL = url
	}
}

// HarnessServeReleases serves the releases in dir as GitHub does macelium's,
// having written their URL to the file at urlFile: dir/latest holds the latest
// version, and dir/<version> a version's files.
func HarnessServeReleases(dir, urlFile string) error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	if err := os.WriteFile(urlFile, []byte("http://"+listener.Addr().String()), 0o644); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		version, _ := os.ReadFile(filepath.Join(dir, "latest"))
		http.Redirect(w, r, "/releases/tag/v"+strings.TrimSpace(string(version)), http.StatusFound)
	})
	mux.HandleFunc("/releases/tag/", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/download/{tag}/{file}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(dir, strings.TrimPrefix(r.PathValue("tag"), "v"), r.PathValue("file")))
	})
	return http.Serve(listener, mux)
}

func stubLog(line string) {
	tty := "no"
	if term.IsTerminal(os.Stdin) {
		tty = "yes"
	}
	f, err := os.OpenFile(os.Getenv("STUB_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s tty=%s\n", line, tty)
}

// HarnessSetUpFrom sets this Mac up from the checkout, as setup does once it
// has found it, after the checks of setup's PreFlight that it reads. Setup
// has offered a newer macelium by then, so this run offers none.
func HarnessSetUpFrom(version, checkout string) int {
	u := NewSession("setup", version).newSetup()
	u.noSelfUpgrade = true
	if u.requireTerminal() && u.requireIgnored() {
		u.from = &checkout
	}
	return u.setUpFromCheckout()
}

// HarnessLoggedStep runs argv as a logged step named name, with its log at
// log and a tick of tick, and returns its exit status and how it recorded
// the step, as "<name>\t<result>".
func HarnessLoggedStep(name, log string, tick time.Duration, argv []string) (int, string) {
	r := NewSession("", "").newRun()
	r.tick = tick
	r.useStepLog(log)
	status := r.runLoggedStep(name, command(argv...))
	var results []string
	for _, res := range r.stepResults {
		results = append(results, res.name+"\t"+res.result)
	}
	return status, strings.Join(results, "\n")
}

// HarnessInstallGuard installs the guard hooks into the checkout at repo,
// as setup does, for the tests' state repos, which no setup connects.
func HarnessInstallGuard(repo string) error {
	_, err := guard.New(platform.Current().GuardPath).Install(NewSession("", "").newRun().executor(), &component.Env{Repo: repo})
	return err
}

// HarnessRecordSync records which of this Mac's files are as the state repo
// gives them, as the end of resolve's Apply does, for the tests to start from
// a Mac that was synced.
func HarnessRecordSync() error {
	checkout, err := chezmoiCheckout()
	if err != nil {
		return err
	}
	s := NewSession("", "")
	env := s.env()
	env.Repo = checkout
	return dotfiles.RecordSync(env)
}
