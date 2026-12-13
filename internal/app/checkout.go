package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/declare"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// The manifest, macelium.conf at the state repo's root, is a declaration
// file of these, each path relative to the state repo's root:
//
//	contract <n>       the contract it is written to; required
//	brewfile <path>    default Brewfile
//	settings <path>    default macos.sh
//	apps <dir>         default apps
//	init_notes <path>  no default
//
// and, from sharedContract, a <key> <value> per setting of configSettings it
// sets for every Mac, the value the rest of the line.
//
// manifestDeclarations holds the declarations each contract takes, by
// contract.
var manifestDeclarations = map[int][]string{
	baseContract:             pathDeclarations,
	sharedContract:           append(slices.Clone(pathDeclarations), SettingKeys()...),
	dotfiles.PatternContract: append(slices.Clone(pathDeclarations), SettingKeys()...),
}

var pathDeclarations = []string{"contract", "brewfile", "settings", "apps", "init_notes"}

// baseContract is the first contract, which a new state repo is written to
// until it sets a setting; sharedContract is the first whose manifest takes
// settings.
const (
	baseContract   = 1
	sharedContract = 2
)

// manifest is what a checkout's macelium.conf declares: the state repo's
// paths, by declaration, and the settings it sets for every Mac, by key.
type manifest struct {
	paths, settings map[string]string
}

// missingSourceError is chezmoiCheckout's failure when the source directory
// chezmoi names does not exist.
type missingSourceError struct{ msg string }

func (e missingSourceError) Error() string { return e.msg }

// chezmoiCheckout returns the checkout chezmoi's config names, or why it
// was not found.
func chezmoiCheckout() (string, error) {
	command := "chezmoi source-path"
	out, status := chezmoi.ConfiguredSource()
	if status == 0 {
		// chezmoi source-path may name the .chezmoiroot directory inside the
		// checkout, so the checkout is the git top level of what it prints.
		source := out
		command = "git -C " + source + " rev-parse --show-toplevel"
		out, status = run.Capture(nil, "git", "-C", source, "rev-parse", "--show-toplevel")
		if status == 0 {
			return out, nil
		}
		if _, err := os.Stat(source); errors.Is(err, fs.ErrNotExist) {
			return "", missingSourceError{run.Failure(command, out, status)}
		}
	}
	return "", errors.New(run.Failure(command, out, status))
}

// findCheckout sets the session's checkout to the one chezmoi's config
// names, or repoDetail to why it was not found.
func (s *Session) findCheckout() {
	checkout, err := chezmoiCheckout()
	if err != nil {
		s.repo, s.repoDetail = "", "checkout not found: "+err.Error()
		s.missingSource = errors.As(err, new(missingSourceError))
		return
	}
	s.useCheckout(checkout)
}

// useCheckout sets the session's checkout once its manifest loads, or
// repoDetail to why the manifest refused.
func (s *Session) useCheckout(checkout string) {
	if s.loadManifest(checkout) {
		s.repo = checkout
		if s.history.Repo.Before == "" {
			s.history.Repo.Before = head(checkout)
		}
	} else {
		s.repo, s.manifestFailed = "", true
	}
}

func (s *Session) chezmoiConfigDir() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "chezmoi")
	}
	return filepath.Join(s.home, ".config", "chezmoi")
}

func (s *Session) chezmoiCacheDir() string {
	if dir := os.Getenv("XDG_CACHE_HOME"); dir != "" {
		return filepath.Join(dir, "chezmoi")
	}
	return filepath.Join(s.home, ".cache", "chezmoi")
}

// dataHome returns the XDG data directory, where chezmoi's default source
// directory and macelium's state repos go. The XDG spec has a relative
// $XDG_DATA_HOME ignored.
func (s *Session) dataHome() string {
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(s.home, ".local", "share")
}

// chezmoiConfigFile returns the path of chezmoi's config file, or "" when
// there is none.
func (s *Session) chezmoiConfigFile() string {
	for _, ext := range []string{"toml", "yaml", "json", "jsonc"} {
		config := filepath.Join(s.chezmoiConfigDir(), "chezmoi."+ext)
		if paths.Exists(config) {
			return config
		}
	}
	return ""
}

// neverSetUp reports whether findCheckout found this Mac never set up: no
// checkout, with no chezmoi config, and not for a manifest it can't read.
func (s *Session) neverSetUp() bool {
	return s.repo == "" && !s.manifestFailed && s.chezmoiConfigFile() == ""
}

// refuseMissingCheckout stops diff or resolve when findCheckout found no
// checkout. With no chezmoi config this Mac was never set up, so why
// chezmoi's default source is not a checkout is left out.
func (r *Run) refuseMissingCheckout() {
	switch {
	case r.chezmoiConfigFile() == "":
		r.refuse("macelium isn't set up: no state repo on this Mac. Run `macelium setup`.")
	case r.missingSource:
		r.refuse("can't find the state repo. It may have been moved or deleted. Run `macelium setup` to see how to fix it.", component.Indent(r.repoDetail))
	default:
		r.refuse("couldn't look up the state repo:", component.Indent(r.repoDetail))
	}
}

// refuseForeignChezmoi changes nothing. It fails, having recorded how to
// remove it, when this Mac has a chezmoi setup that is not macelium's, whose config
// setup's chezmoi init would replace: a config file whose source is not
// in a checkout with macelium.conf at its root, or no config file and a
// source directory that is not empty.
func (r *Run) refuseForeignChezmoi() bool {
	sourceDir := filepath.Join(r.dataHome(), "chezmoi")
	// The source step 3 names, which is the one chezmoi's config names, when
	// chezmoi can say.
	source := "wherever its config names it"
	switchTo := "macelium manages chezmoi itself. To switch to macelium:"
	var reason string
	if found := r.chezmoiConfigFile(); found != "" {
		out, err := chezmoiCheckout()
		switch {
		case err != nil:
			reason = found + " names no source in a git checkout: " + err.Error() + "\nIf it named a macelium checkout that has moved or been removed, delete " + found + ", then run `macelium setup <owner>/<repo> <checkout>`, naming where the checkout is now, or with no path to clone it again."
			switchTo = "If it is a chezmoi setup of your own, macelium manages chezmoi itself. To switch to macelium:"
		case !paths.IsFile(filepath.Join(out, "macelium.conf")):
			reason = found + " names a source in " + out + ", which has no macelium.conf"
		default:
			return true
		}
		if named, status := chezmoi.ConfiguredSource(); status == 0 {
			source = named
		}
	} else if paths.IsDir(sourceDir) && !paths.EmptyDir(sourceDir) {
		reason = sourceDir + " holds a chezmoi source, and there is no chezmoi config"
		source = sourceDir
	} else {
		return true
	}
	r.refuse("this Mac has a chezmoi setup that is not macelium's: "+reason, "\n"+strings.Join([]string{
		switchTo,
		"  1. Save the old chezmoi source if it holds anything not saved elsewhere, such as commits not pushed.",
		"  2. Keep a copy of any age or gpg key file the old setup uses, such as one in " + r.chezmoiConfigDir() + ".",
		"  3. Delete chezmoi's config and state, in " + r.chezmoiConfigDir() + ", its cache, in " + r.chezmoiCacheDir() + ", and its source, " + source + ". The files chezmoi wrote to your home folder stay in place.",
		"  4. Run macelium " + r.Sub + " again.",
		"`macelium setup` then asks about the files left in place.",
	}, "\n"))
	return false
}

// loadManifest sets the state repo's paths from the checkout's
// macelium.conf, or fails with repoDetail set to why the manifest refused.
func (s *Session) loadManifest(checkout string) bool {
	m, err := readManifest(checkout)
	if err != nil {
		s.repoDetail, s.shared = err.Error(), nil
		s.newerContract = errors.As(err, new(newerContractError))
		s.missingManifest = errors.As(err, new(missingManifestError))
		return false
	}
	s.stateBrewfile, s.stateSettings = m.paths["brewfile"], m.paths["settings"]
	s.stateApps, s.stateInitNotes = m.paths["apps"], m.paths["init_notes"]
	s.shared = &sharedLayer{values: m.settings}
	return true
}

// newerContractError is the manifest's refusal for being written to a
// newer contract than this macelium reads, which an upgrade may resolve.
type newerContractError struct{ msg string }

func (e newerContractError) Error() string { return e.msg }

// missingManifestError is the manifest's refusal for not existing, as in a
// chezmoi source that is not macelium's.
type missingManifestError struct{ msg string }

func (e missingManifestError) Error() string { return e.msg }

// readManifest returns what the checkout's macelium.conf declares, or why the
// manifest refused.
func readManifest(checkout string) (manifest, error) {
	path := checkout + "/macelium.conf"
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return manifest{}, missingManifestError{"no macelium.conf in " + checkout}
	}
	if err != nil {
		return manifest{}, err
	}
	declared, _ := declare.Contract(data)
	if !declare.ContractNumber.MatchString(declared) {
		return manifest{}, errors.New(path + " has no `contract <n>` line naming the contract it is written to")
	}
	contract, err := strconv.Atoi(declared)
	if err != nil || contract > KnownContract {
		return manifest{}, newerContractError{fmt.Sprintf("%s is written to contract %s, and this macelium reads contract %d: upgrade macelium (`brew upgrade macelium`)", path, declared, KnownContract)}
	}
	f, errs, err := declare.Read(path, manifestDeclarations[contract])
	if err != nil {
		return manifest{}, errors.New(path + " does not parse: " + err.Error())
	}
	if len(f.Stray) > 0 {
		return manifest{}, errors.New(path + " holds more than declarations and comments:\n" + strings.Join(f.Stray, "\n"))
	}
	m := manifest{
		paths: map[string]string{
			"brewfile": checkout + "/Brewfile", "settings": checkout + "/macos.sh",
			"apps": checkout + "/apps", "init_notes": "",
		},
		settings: map[string]string{},
	}
	seen := map[string]bool{}
	for _, d := range f.Declarations {
		wrong := func(msg string) { errs = append(errs, fmt.Sprintf("%s:%d: %s", path, d.Line, msg)) }
		if seen[d.Name] {
			wrong(d.Name + " is declared more than once")
			continue
		}
		seen[d.Name] = true
		if setting, ok := findSetting(d.Name); ok {
			value := strings.Join(d.Args, " ")
			shown, err := setting.Check(value)
			if err != nil {
				wrong(d.Name + " " + value + ": " + err.Error())
				continue
			}
			m.settings[d.Name] = shown
			continue
		}
		if len(d.Args) != 1 {
			wrong(d.Name + " takes one argument")
			continue
		}
		arg := d.Args[0]
		switch d.Name {
		case "contract":
			if !declare.ContractNumber.MatchString(arg) {
				wrong("contract " + arg + ": not a contract number")
			}
			continue
		}
		if strings.HasPrefix(arg, "/") {
			wrong(d.Name + " " + arg + ": not a path relative to the state repo's root")
			continue
		}
		m.paths[d.Name] = checkout + "/" + arg
	}
	if len(errs) > 0 {
		return manifest{}, errors.New(path + " declares something wrongly:\n" + strings.Join(errs, "\n"))
	}
	return m, nil
}
