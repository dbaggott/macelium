package platform

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/wording"
)

// Only this package asks which OS macelium runs on, and testneeds, for the
// tests alone.
func TestNothingElseAsksWhichOSItRunsOn(t *testing.T) {
	root := filepath.Join("..", "..")
	allowed := []string{"internal/platform", "internal/testneeds"}
	seen := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(text), "runtime.GOOS") {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if rel == "internal/platform" {
			seen = true
		}
		if !slices.Contains(allowed, filepath.ToSlash(rel)) {
			t.Errorf("%s reads runtime.GOOS: what differs by OS belongs in internal/platform", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !seen {
		t.Error("found no runtime.GOOS in internal/platform, so the search is broken")
	}
}

func TestUseConfiguresThePackagesThatDependOnTheOS(t *testing.T) {
	t.Cleanup(func() { Use(runtime.GOOS) })
	componenttest.Stub(t, "scutil", `[ "$*" = "--get ComputerName" ] && echo "Ann's Mac"`)
	componenttest.Stub(t, "chezmoi", "exit 0")
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for goos, want := range map[string]struct {
		phrase, computer string
		ignoreCase       bool
	}{
		"darwin": {"this Mac", "Ann's Mac", true},
		"linux":  {"this machine", host, false},
	} {
		Use(goos)
		if got := wording.Fill("this {machine}"); got != want.phrase {
			t.Errorf("%s: %q, want %q", goos, got, want.phrase)
		}
		if got := staterepo.ComputerName(); got != want.computer {
			t.Errorf("%s: the computer is %q, want %q", goos, got, want.computer)
		}
		if got := paths.FoldCase("A") == paths.FoldCase("a"); got != want.ignoreCase {
			t.Errorf("%s: case ignored: %v", goos, got)
		}
		if !chezmoi.Installed() {
			t.Errorf("%s: chezmoi is not found", goos)
		}
	}
}

func TestComponentsAreThoseOfTheOSInTheLogLinesOrder(t *testing.T) {
	for goos, want := range map[string]string{
		"darwin": "dotfiles brew repo mise macos apps guard",
		"linux":  "dotfiles repo guard driftcheck",
	} {
		var names []string
		for _, newComponent := range For(goos).Components {
			names = append(names, newComponent().Name())
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("%s: %s, want %s", goos, got, want)
		}
	}
}

// A changed text needs a new guard.Version, which reinstalls every Mac's hooks:
// these are version 2's.
func TestTheMacsGuardHooksKeepTheirText(t *testing.T) {
	if guard.Version != 2 {
		t.Fatalf("guard.Version is %d: replace the hashes with its hooks'", guard.Version)
	}
	for hook, want := range map[string]string{
		"pre-commit": "015ba9fd50f5f263350072831a2a49f599bf4cf736fe787e0096afe6e12977d5",
		"pre-push":   "d17ffca79f56e1c0044ddf876b76f55f2976ebbbe2bbf9e7dce146c30d99f933",
	} {
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(guard.Script(hook, mac.GuardPath)))); got != want {
			t.Errorf("%s: %s, want %s", hook, got, want)
		}
	}
}

// The hook's PATH line, run by bash, finds a macelium in ~/.local/bin.
func TestTheLinuxGuardHooksFindMaceliumInItsOwnFolder(t *testing.T) {
	script := guard.Script("pre-commit", linux.GuardPath)
	i := strings.Index(script, "\nPATH=")
	line, _, _ := strings.Cut(script[i+1:], "\n")
	home := t.TempDir()
	bin := filepath.Join(home, ".local/bin")
	componenttest.Write(t, filepath.Join(bin, "macelium"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(bin, "macelium"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/bash", "-c", line+"\ncommand -v macelium")
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != filepath.Join(bin, "macelium") {
		t.Errorf("%s: found %q, %v", line, out, err)
	}
}

func TestPasswdShellAsksGetentThenReadsTheFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "passwd")
	componenttest.Write(t, file, "root:x:0:0:root:/root:/bin/sh\nann:x:1000:1000:Ann,,,:/home/ann:/bin/zsh\nannex:x:1001:1001::/home/annex:/bin/dash\n")
	for _, tt := range []struct{ name, getent, user, want string }{
		{"getent's answer", `[ "$*" = "passwd ann" ] && echo "ann:*:1000:1000::/home/ann:/usr/bin/fish"`, "ann", "/usr/bin/fish"},
		{"getent failing", "exit 2", "ann", "/bin/zsh"},
		{"no such user", "exit 2", "bob", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			componenttest.Stub(t, "getent", tt.getent)
			got, err := passwdShell(file, tt.user)
			if got != tt.want || (err == nil) != (tt.want != "") {
				t.Errorf("%q, %v, want %q", got, err, tt.want)
			}
		})
	}
	t.Run("no getent", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got, err := passwdShell(file, "ann"); got != "/bin/zsh" {
			t.Errorf("%q, %v", got, err)
		}
	})
}

func TestDirectoryServiceShellReadsTheUsersRecord(t *testing.T) {
	componenttest.Stub(t, "dscl", `[ "$*" = ". -read /Users/ann UserShell" ] && echo "UserShell: /bin/zsh"`)
	if got, err := directoryServiceShell("ann"); got != "/bin/zsh" {
		t.Errorf("%q, %v", got, err)
	}
	if got, err := directoryServiceShell("bob"); err == nil {
		t.Errorf("%q, want an error", got)
	}
}

func TestLinuxOpensABrowserOnlyWhereThereIsAnOpener(t *testing.T) {
	path := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if linux.OpenBrowser("https://example.com") {
		t.Error("opened a browser with no xdg-open")
	}
	t.Setenv("PATH", path)
	componenttest.Stub(t, "xdg-open", "exit 0")
	if !linux.OpenBrowser("https://example.com") {
		t.Error("did not run xdg-open")
	}
}

func TestTheChezmoiBesideMaceliumIsRunThroughItsLink(t *testing.T) {
	home := t.TempDir()
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	version := filepath.Join(home, linuxVersions, "1.0.0")
	componenttest.Write(t, filepath.Join(version, "macelium"), "")
	link := filepath.Join(home, linuxCommand)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(version, "macelium"), link); err != nil {
		t.Fatal(err)
	}
	if got := chezmoiBeside(link); got != "chezmoi" {
		t.Errorf("with none beside it, runs %s", got)
	}
	beside := filepath.Join(version, "chezmoi")
	if err := os.WriteFile(beside, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := chezmoiBeside(link); got != beside {
		t.Errorf("runs %s, want %s", got, beside)
	}
}
