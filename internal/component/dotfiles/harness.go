//go:build harness

package dotfiles

import "os"

func init() {
	if dir := os.Getenv("MACELIUM_HARNESS_NIX_STORE"); dir != "" {
		nixStoreDir = dir
	}
}
