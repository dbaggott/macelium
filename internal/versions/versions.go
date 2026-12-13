// Package versions compares version strings.
package versions

import (
	"regexp"
	"strings"
)

var versionSeparator = regexp.MustCompile(`[^0-9A-Za-z]+`)

// Compare compares two versions part by part, a part one lacks
// being 0: order is negative when a is older than b, and positive when it
// is newer. ok is false when the first parts to differ are not both numbers.
func Compare(a, b string) (order int, ok bool) {
	as, bs := versionSeparator.Split(a, -1), versionSeparator.Split(b, -1)
	for i := range max(len(as), len(bs)) {
		x, y := "0", "0"
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		if x == y {
			continue
		}
		if strings.Trim(x, "0123456789")+strings.Trim(y, "0123456789") != "" {
			return 0, false
		}
		x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
		if len(x) != len(y) {
			return len(x) - len(y), true
		}
		if x != y {
			return strings.Compare(x, y), true
		}
	}
	return 0, true
}
