package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
)

const macGuardPath = "/opt/homebrew/bin:/usr/local/bin"

var mac = &Platform{
	OS:      dotfiles.MacOS,
	Machine: "Mac",
	Components: []func() component.Component{
		dotfiles.New,
		brew.New,
		repo.New,
		mise.New,
		macos.New,
		apps.New,
		guardHooks(macGuardPath),
	},

	Unmet: func() string {
		if findBrew() {
			return ""
		}
		return "Homebrew is not installed: see https://brew.sh"
	},
	Chezmoi:         func() string { return chezmoi.Name },
	GetChezmoi:      "brew install chezmoi",
	Upgrade:         "brew upgrade macelium",
	ConnectNote:     fileVaultNote,
	StartDriftCheck: startBrewService,
	StopChecks:      ", or `brew services stop macelium` to stop these checks",
	Drift:           notifications{},
	ManualSteps:     macManualSteps,
	Parts: map[string]func(string) error{
		"brewfile": brew.CheckEntries,
		"settings": func(path string) error {
			if _, why := settings.Load(path, "", nil); why != "" {
				return errors.New(why)
			}
			return nil
		},
		"apps": nil,
	},

	// The Homebrew formula's service names the drift log in it separately.
	Logs:         "Library/Logs/macelium",
	GuardPath:    macGuardPath,
	AccountShell: directoryServiceShell,
	// As System Settings shows it.
	ComputerName: func() string {
		name, _ := run.Output("scutil", "--get", "ComputerName")
		return name
	},
	OpenBrowser: func(url string) bool {
		_ = run.Command("open", url).Run()
		return true
	},
	IgnoreCase: true,
}

// findBrew puts Homebrew on PATH when it is installed but not there, as a
// new Mac's shell has it before its config does. It fails when there is no
// Homebrew.
func findBrew() bool {
	if run.Lookable("brew") {
		return true
	}
	for _, prefix := range []string{"/opt/homebrew", "/usr/local"} {
		if info, err := os.Stat(prefix + "/bin/brew"); err == nil && info.Mode()&0o111 != 0 {
			os.Setenv("HOMEBREW_PREFIX", prefix)
			os.Setenv("HOMEBREW_CELLAR", prefix+"/Cellar")
			repository := prefix
			if prefix == "/usr/local" {
				repository = prefix + "/Homebrew"
			}
			os.Setenv("HOMEBREW_REPOSITORY", repository)
			os.Setenv("PATH", prefix+"/bin:"+prefix+"/sbin:"+os.Getenv("PATH"))
			return true
		}
	}
	return false
}

// fileVaultNote says so when FileVault is off, and nothing when fdesetup fails
// or prints anything else.
func fileVaultNote() (lines []string, warning string) {
	out, status := run.Output("fdesetup", "status")
	// Its first line only, as it may print more after it.
	if status != 0 || strings.SplitN(out, "\n", 2)[0] != "FileVault is Off." {
		return nil, ""
	}
	return []string{
		"FYI: Your macOS FileVault is off. Enabling it is generally considered a security",
		"best practice. If you want it, enable it through System Settings. Macelium will",
		"work either way, and you can enable it after this process completes.",
	}, "FileVault is off: enable it through System Settings → Privacy & Security → FileVault if you want it."
}

// startBrewService starts the drift check, a Homebrew service, through the
// state repo's entry for it.
func startBrewService(x component.Executor, env *component.Env) (bool, error) {
	if !paths.Exists(env.Brewfile) {
		return false, nil
	}
	return brew.StartSelfService(x, env)
}

// macManualSteps returns the steps those the machine shows undone first.
func macManualSteps(env *component.Env) []string {
	// The shell that ran setup started before chezmoi wrote its config.
	steps := []string{"Run `exec zsh -l`, so this shell reads its new config."}
	if paths.Exists(env.Settings) {
		if l := loadSettings(env); l != nil {
			for _, note := range macos.SandboxNotes(env.Home, l) {
				steps = append(steps, note+".")
			}
		}
	}
	steps = append(steps, "Open each newly installed app once, granting the permissions it asks for.")
	files, _ := filepath.Glob(filepath.Join(env.Apps, "*", "manual-steps"))
	for _, f := range files {
		if !paths.IsFile(f) {
			continue
		}
		data, _ := os.ReadFile(f)
		for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				steps = append(steps, line)
			}
		}
	}
	return append(steps, "Enter license keys, and set login items.")
}

// loadSettings reads the settings lists, or returns nil when it can't.
func loadSettings(env *component.Env) *settings.List {
	recorded, err := ignored.Keys(env.Home)
	if err != nil {
		return nil
	}
	l, _ := settings.Load(env.Settings, settings.LocalList(env.Home), recorded)
	return l
}

// directoryServiceShell returns the user's shell as the directory service
// records it.
func directoryServiceShell(username string) (string, error) {
	out, status := run.Output("dscl", ".", "-read", "/Users/"+username, "UserShell")
	if shell := strings.TrimSpace(strings.TrimPrefix(out, "UserShell:")); status == 0 && shell != "" {
		return shell, nil
	}
	return "", fmt.Errorf("`dscl` has no shell for %s", username)
}
