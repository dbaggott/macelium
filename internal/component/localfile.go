package component

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/history"
)

// LocalFileMode is the mode macelium writes this Mac's own files with.
const LocalFileMode = 0o600

// ReadText returns a file's text, or "" when it does not exist.
func ReadText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

// WriteLocalFile writes one of this Mac's own files with LocalFileMode, creating its
// directory, after rec saves what it holds as an edit by the writer by, for why.
func WriteLocalFile(rec *history.Record, by string, why history.Why, path, text string) error {
	if err := rec.SaveFile(history.Change{Path: path, Effect: history.Edit, By: by, Why: why}); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(text), LocalFileMode); err != nil {
		return err
	}
	return os.Chmod(path, LocalFileMode)
}
