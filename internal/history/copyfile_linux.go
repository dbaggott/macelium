package history

// copyFile copies a regular file with its mode.
func copyFile(from, to string) error { return copyBytes(from, to) }
