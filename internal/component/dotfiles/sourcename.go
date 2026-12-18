package dotfiles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/run"
)

// sourceNameOf returns the path chezmoi gives the source of the file rel, from
// the home directory, in the source of the directory under, which rel is in, or
// "" for a file chezmoi does not keep, of only blank space. It depends on the
// modes of the file and its directories, and on what goes into the state repo,
// a. It comes from chezmoi add, run on a private copy, with a source, a config and a
// state that are empty, so that nothing of the user's decides them or is
// changed.
func sourceNameOf(home, rel, under string, a addedFile) (name string, err error) {
	// Mode 0700, as the copy can hold secrets.
	temp, err := os.MkdirTemp("", "macelium-add-")
	if err != nil {
		return "", err
	}
	// chezmoi adds nothing from its config's directory, or under it.
	staged, source, own := filepath.Join(temp, "home"), filepath.Join(temp, "source"), filepath.Join(temp, "chezmoi")
	defer func() {
		// A directory its owner can't write to can't be emptied.
		_ = filepath.WalkDir(staged, func(path string, entry os.DirEntry, _ error) error {
			if entry != nil && entry.IsDir() {
				_ = os.Chmod(path, 0o700)
			}
			return nil
		})
		err = errors.Join(err, os.RemoveAll(temp))
	}()
	file, config := filepath.Join(staged, rel), filepath.Join(own, "config.json")
	if err := errors.Join(
		os.MkdirAll(filepath.Dir(file), 0o700),
		os.Mkdir(source, 0o700),
		os.Mkdir(own, 0o700),
		os.WriteFile(file, []byte(a.source), 0o600),
		os.WriteFile(config, []byte("{}"), 0o600),
	); err != nil {
		return "", err
	}
	for at := rel; at != "."; at = filepath.Dir(at) {
		info, err := os.Stat(filepath.Join(home, at))
		if err != nil {
			return "", err
		}
		mode := info.Mode().Perm()
		// A link borrows the mode of what it leads to, which can be read-only,
		// as in /nix/store: adopting it leaves one its owner can write.
		if isLink(filepath.Join(home, at)) {
			mode |= 0o200
		}
		if err := os.Chmod(filepath.Join(staged, at), mode); err != nil {
			return "", err
		}
	}
	empty := []string{"--config", config, "--persistent-state", filepath.Join(own, "state.boltdb")}
	flags := append(slices.Clip(empty), "--source", source, "--destination", filepath.Join(staged, under), file)
	// macelium's own scan decides about secrets.
	args := []string{"--secrets", "ignore"}
	if out, status := chezmoi.Add(append(args, flags...)...); status != 0 {
		return "", errors.New(run.Failure("chezmoi add", out, status))
	}
	out, status := chezmoi.SourcePath(flags...)
	if status != 0 {
		return "", nil
	}
	return filepath.Rel(source, out)
}
