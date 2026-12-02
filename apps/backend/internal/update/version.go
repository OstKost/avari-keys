// Package update contains helpers for checking node releases.
package update

import (
	"fmt"
	"regexp"
	"strings"
)

var semverPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

// CompareVersions compares complete v-prefixed semantic version tags.
// Build metadata does not affect precedence. Invalid tags return an error.
func CompareVersions(a, b string) (int, error) {
	x, y := semverPattern.FindStringSubmatch(a), semverPattern.FindStringSubmatch(b)
	if x == nil || y == nil {
		return 0, fmt.Errorf("invalid semantic version: %q or %q", a, b)
	}
	for _, v := range [][]string{x, y} {
		for _, id := range strings.Split(v[4], ".") {
			if len(id) > 1 && id[0] == '0' && numeric(id) {
				return 0, fmt.Errorf("invalid semantic version prerelease: %q", id)
			}
		}
	}
	for i := 1; i <= 3; i++ {
		if c := compareNumber(x[i], y[i]); c != 0 {
			return c, nil
		}
	}
	if x[4] == "" && y[4] == "" {
		return 0, nil
	}
	if x[4] == "" {
		return 1, nil
	}
	if y[4] == "" {
		return -1, nil
	}
	p, q := strings.Split(x[4], "."), strings.Split(y[4], ".")
	for i := 0; i < len(p) && i < len(q); i++ {
		pn, qn := numeric(p[i]), numeric(q[i])
		if pn && qn {
			if c := compareNumber(p[i], q[i]); c != 0 {
				return c, nil
			}
		} else if pn != qn {
			if pn {
				return -1, nil
			}
			return 1, nil
		} else if p[i] != q[i] {
			if p[i] < q[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	if len(p) < len(q) {
		return -1, nil
	}
	if len(p) > len(q) {
		return 1, nil
	}
	return 0, nil
}
func numeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func compareNumber(a, b string) int {
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
