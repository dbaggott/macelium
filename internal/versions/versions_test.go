package versions

import "testing"

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		order int
		ok    bool
	}{
		{"5.2.0", "5.3.0", -1, true},
		{"5.10", "5.9", 1, true},
		{"5.3", "5.3.0", 0, true},
		{"5.03", "5.3", 0, true},
		{"3.22.3", "3.22.3+105", -1, true},
		{"1.2b3", "1.2b3", 0, true},
		{"1.2b3", "1.2b4", 0, false},
		{"2.0", "1.2b4", 1, true},
	} {
		order, ok := Compare(c.a, c.b)
		if ok != c.ok || order < 0 != (c.order < 0) || order > 0 != (c.order > 0) {
			t.Errorf("%s and %s: %d, %v", c.a, c.b, order, ok)
		}
	}
}
