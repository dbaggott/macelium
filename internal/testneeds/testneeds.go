// Package testneeds skips the tests that can't run on the system they are on.
package testneeds

import (
	"runtime"
	"testing"
)

// Mac skips the test anywhere but on a Mac, naming what it needs of one.
func Mac(t *testing.T, what string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skipf("needs %s, which only a Mac has", what)
	}
}
