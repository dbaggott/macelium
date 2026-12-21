package brew

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

var _ component.PasswordAsker = (*Component)(nil)

// AsksPassword returns the items of decisions that Restore installs first,
// since they ask for a password.
func (c *Component) AsksPassword(decisions []component.Decision) []component.Item {
	return c.needsPassword(c.restoring(decisions))
}

// needsPassword returns those of items whose install or upgrade is known to
// use sudo: an App Store app, which mas installs as root, and a cask that
// installs, or whose old version is removed, with it.
func (c *Component) needsPassword(items []component.Item) []component.Item {
	var casks []string
	for _, item := range items {
		if word, name, ok := itemEntry(item); ok && word == "cask" {
			casks = append(casks, name)
		}
	}
	infos := c.describe(casks)
	return slices.DeleteFunc(slices.Clone(items), func(item component.Item) bool {
		word, name, ok := itemEntry(item)
		switch {
		case ok && word == "mas":
			return false
		case ok && word == "cask":
			upgrade := item.Kind == component.Outdated
			return !c.installsWithSudo(name, map[string]bool{}) && (!upgrade || !infos[name].removedWithSudo())
		}
		return true
	})
}

// installsWithSudo reports whether installing the cask named uses sudo, for
// itself or for a cask it needs that Homebrew has not installed. seen are
// those already asked about, which a cycle would come back to.
func (c *Component) installsWithSudo(name string, seen map[string]bool) bool {
	seen[name] = true
	info := c.describe([]string{name})[name]
	if info.installsWithSudo() {
		return true
	}
	var needs struct {
		Cask []string `json:"cask"`
	}
	_ = json.Unmarshal(info.DependsOn, &needs)
	return slices.ContainsFunc(needs.Cask, func(needed string) bool {
		return !seen[needed] && c.describe([]string{needed})[needed].Installed == nil && c.installsWithSudo(needed, seen)
	})
}

// installsWithSudo reports whether one of the cask's artifacts always uses
// sudo to install, as the artifacts Homebrew's requires_sudo? holds for do.
func (c cask) installsWithSudo() bool {
	return slices.ContainsFunc(c.Artifacts, func(artifact map[string]json.RawMessage) bool {
		if artifact["pkg"] != nil || artifact["keyboard_layout"] != nil {
			return true
		}
		var installers []struct {
			Script struct {
				Sudo bool `json:"sudo"`
			} `json:"script"`
		}
		_ = json.Unmarshal(artifact["installer"], &installers)
		for _, installer := range installers {
			if installer.Script.Sudo {
				return true
			}
		}
		for _, phase := range []string{"preflight_steps", "postflight_steps"} {
			var groups []struct {
				Steps []struct {
					Type string `json:"type"`
					// true, or "if_needed", which may not use it.
					Sudo any `json:"sudo"`
				} `json:"steps"`
			}
			_ = json.Unmarshal(artifact[phase], &groups)
			for _, group := range groups {
				for _, step := range group.Steps {
					if step.Sudo == true || step.Type == "delete_keychain_certificate" {
						return true
					}
				}
			}
		}
		return false
	})
}

// launchFolders hold the services that only root can remove.
var launchFolders = []string{"/Library/LaunchAgents", "/Library/LaunchDaemons"}

// removedWithSudo reports whether removing the cask's installed version, as
// an upgrade does, uses sudo on this Mac: always for a package's receipts or a
// kernel extension, and for a file or a service of root's when it is here.
func (c cask) removedWithSudo() bool {
	return slices.ContainsFunc(c.Artifacts, func(artifact map[string]json.RawMessage) bool {
		var stanzas []map[string]json.RawMessage
		_ = json.Unmarshal(artifact["uninstall"], &stanzas)
		for _, stanza := range stanzas {
			if stanza["pkgutil"] != nil || stanza["kext"] != nil || slices.ContainsFunc(oneOrMore(stanza["delete"]), present) {
				return true
			}
			for _, service := range oneOrMore(stanza["launchctl"]) {
				for _, folder := range launchFolders {
					if present(filepath.Join(folder, service+".plist")) {
						return true
					}
				}
			}
		}
		return false
	})
}

// oneOrMore returns the strings of a directive, which brew info gives as one
// string or a list.
func oneOrMore(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var several []string
	_ = json.Unmarshal(raw, &several)
	return several
}

// present reports whether this Mac has a path matching pattern, a glob that
// may start with ~.
func present(pattern string) bool {
	if rest, ok := strings.CutPrefix(pattern, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		pattern = filepath.Join(home, rest)
	}
	found, _ := filepath.Glob(pattern)
	return len(found) > 0
}
