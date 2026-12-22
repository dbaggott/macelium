// Package paths answers what a path names on disk and whether two name the
// same file, writes a file whole, and names the folder of macelium's config.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ignoreCase is whether two paths that differ only in letter case name one
// file, as they do on a Mac's volume.
var ignoreCase = runtime.GOOS == "darwin"

// SetIgnoreCase sets whether two paths that differ only in letter case name one
// file, so that a test covers both whatever it runs on, and returns what it was.
func SetIgnoreCase(ignore bool) (was bool) {
	was, ignoreCase = ignoreCase, ignore
	return was
}

// FoldCase returns path, or a pattern of paths, in the one letter case that
// every spelling of the same path has: lower case where case is ignored, and
// as it is where it isn't.
func FoldCase(path string) string {
	if ignoreCase {
		return strings.ToLower(path)
	}
	return path
}

// Comparable returns path as every check of whether two paths are the same
// file compares it: with its letter case folded, as FoldCase has it, and the
// symlinks in it resolved, as git resolves the checkout's. Without whole,
// its last element is not resolved: a file that is a symlink, as chezmoi can
// make a dotfile, is compared by its own path.
func Comparable(path string, whole bool) string {
	dir, rest := path, ""
	if !whole {
		dir, rest = filepath.Dir(path), filepath.Base(path)
	}
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return FoldCase(filepath.Join(real, rest))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return FoldCase(filepath.Join(dir, rest))
		}
		dir, rest = parent, filepath.Join(filepath.Base(dir), rest)
	}
}

func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func IsFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// EmptyDir reports whether path is a directory holding nothing.
func EmptyDir(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) == 0
}

// WriteAtomic writes data to path with perm, creating its directory, by
// writing beside it and renaming over it, so no reader sees half a file.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	// On disk before the rename, so a crash leaves the old file or the new
	// one, never an empty one.
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// MaceliumConfig returns the folder of macelium's config and the files it
// keeps for this Mac only.
func MaceliumConfig(home string) string {
	return filepath.Join(home, ".config/macelium")
}
