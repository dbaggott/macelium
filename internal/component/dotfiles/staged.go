package dotfiles

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/run"
)

// stagedFile is a file to add to the state repo, which chezmoi add takes from a
// private copy, so that chezmoi names its source and what goes in is what was
// shown.
type stagedFile struct {
	// rel is its path from the home directory, and modes the mode of it and of
	// each directory it is in there, by that path.
	rel   string
	modes map[string]os.FileMode
	addedFile
}

// modesOf returns the modes a stagedFile of the file rel has.
func modesOf(home, rel string) (map[string]os.FileMode, error) {
	modes := map[string]os.FileMode{}
	for ; rel != "."; rel = filepath.Dir(rel) {
		info, err := os.Stat(filepath.Join(home, rel))
		if err != nil {
			return nil, err
		}
		modes[rel] = info.Mode().Perm()
	}
	return modes, nil
}

// add runs chezmoi add, with config, JSON, as its config, on a copy of the
// file, into the source directory source, which is that of the directory under,
// from the home directory. It returns the new source's path from there, or ""
// when chezmoi adds nothing, as for a file that .chezmoiignore names or one of
// only blank space.
func (f stagedFile) add(source, under string, config []byte) (added string, err error) {
	// Mode 0700, as the copy can hold secrets.
	temp, err := os.MkdirTemp("", "macelium-add-")
	if err != nil {
		return "", err
	}
	home := filepath.Join(temp, "home")
	defer func() {
		// A directory its owner can't write to can't be emptied.
		_ = filepath.WalkDir(home, func(path string, entry os.DirEntry, _ error) error {
			if entry != nil && entry.IsDir() {
				_ = os.Chmod(path, 0o700)
			}
			return nil
		})
		err = errors.Join(err, os.RemoveAll(temp))
	}()
	// chezmoi adds nothing from its config's directory, or under it.
	own := filepath.Join(temp, "chezmoi")
	file, configFile := filepath.Join(home, f.rel), filepath.Join(own, "config.json")
	if err := errors.Join(
		os.MkdirAll(filepath.Dir(file), 0o700),
		os.Mkdir(own, 0o700),
		os.WriteFile(file, []byte(f.source), 0o600),
		os.WriteFile(configFile, config, 0o600),
	); err != nil {
		return "", err
	}
	for rel := f.rel; rel != "."; rel = filepath.Dir(rel) {
		if err := os.Chmod(filepath.Join(home, rel), f.modes[rel]); err != nil {
			return "", err
		}
	}
	flags := []string{
		"--config", configFile, "--persistent-state", filepath.Join(own, "state.boltdb"),
		"--source", source, "--destination", filepath.Join(home, under), file,
	}
	// macelium's own scan decides about secrets.
	args := []string{"add", "--secrets", "ignore", "--encrypt=false"}
	if f.template {
		args = append(args, "--template")
	}
	if out, status := run.Capture(nil, "chezmoi", append(args, flags...)...); status != 0 {
		return "", errors.New(run.Failure("chezmoi add", out, status))
	}
	out, status := run.Output("chezmoi", append([]string{"source-path"}, flags...)...)
	if status != 0 {
		return "", nil
	}
	return filepath.Rel(source, out)
}

// name returns the path that add gives the file's source in the source of the
// directory under, or "" when chezmoi does not add it, by adding it to an empty
// source.
func (f stagedFile) name(under string) (name string, err error) {
	source, err := os.MkdirTemp("", "macelium-add-")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(source)) }()
	return f.add(source, under, []byte("{}"))
}

// configForAdding returns chezmoi's config, which .chezmoiignore can read,
// without what would have chezmoi add commit or push before the review: git's
// automatic steps, and the hooks on add.
func configForAdding() ([]byte, error) {
	const command = "chezmoi dump-config"
	out, errs, status := run.Split("chezmoi", "dump-config", "--format=json")
	if status != 0 {
		return nil, errors.New(run.Failure(command, strings.TrimSpace(errs), status))
	}
	config, sections := map[string]json.RawMessage{}, struct{ Git, Hooks map[string]json.RawMessage }{}
	if err := errors.Join(json.Unmarshal([]byte(out), &config), json.Unmarshal([]byte(out), &sections)); err != nil {
		return nil, errors.New(command + " printed no JSON: " + err.Error())
	}
	for key := range sections.Git {
		if strings.HasPrefix(strings.ToLower(key), "auto") {
			delete(sections.Git, key)
		}
	}
	delete(sections.Hooks, "add")
	var err error
	if config["git"], err = json.Marshal(sections.Git); err != nil {
		return nil, err
	}
	if config["hooks"], err = json.Marshal(sections.Hooks); err != nil {
		return nil, err
	}
	return json.Marshal(config)
}
