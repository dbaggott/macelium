package history

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// The flags chflags calls uchg and uappnd, which keep a file from being deleted.
const undeletable = 0x2 | 0x4

// copyFile copies a regular file with its mode: as an APFS clone, which takes no
// space, or byte by byte where there can't be one. A clone keeps the file's
// flags, so it loses those that would keep it from being deleted.
func copyFile(from, to string) error {
	if unix.Clonefile(from, to, unix.CLONE_NOFOLLOW|unix.CLONE_NOOWNERCOPY) != nil {
		return copyBytes(from, to)
	}
	info, err := os.Lstat(to)
	if err != nil {
		return err
	}
	if flags := info.Sys().(*syscall.Stat_t).Flags; flags&undeletable != 0 {
		return unix.Chflags(to, int(flags&^undeletable))
	}
	return nil
}
