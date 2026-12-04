package component

import (
	"errors"
	"os"
	"path/filepath"
)

// OverlayMode is the mode macelium writes this Mac's overlay files with.
const OverlayMode = 0o600

// ReadText returns a file's text, or "" when it does not exist.
func ReadText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

// WriteOverlay writes an overlay file with OverlayMode, creating its
// directory.
func WriteOverlay(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(text), OverlayMode); err != nil {
		return err
	}
	return os.Chmod(path, OverlayMode)
}
