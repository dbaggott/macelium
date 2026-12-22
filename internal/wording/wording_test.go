package wording

import (
	"runtime"
	"testing"
)

func TestFillNamesTheComputerByItsOS(t *testing.T) {
	t.Cleanup(func() { SetOS(runtime.GOOS) })
	for goos, want := range map[string]string{
		"darwin": "This Mac's files, kept on this Mac only",
		"linux":  "This machine's files, kept on this machine only",
	} {
		SetOS(goos)
		if got := Fill("This {machine}'s files, kept on this {machine} only"); got != want {
			t.Errorf("%s: %q, want %q", goos, got, want)
		}
	}
}
