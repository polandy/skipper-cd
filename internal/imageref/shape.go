// Package imageref reads what an image reference says about its version (ADR-0054, ADR-0074).
package imageref

import (
	"strconv"
	"strings"
)

// Shape is a version-shaped tag: optional "v", numeric components, verbatim suffix; only equal shapes compare.
type Shape struct {
	prefix string // "v" or ""
	nums   []int
	suffix string // "-alpine", "" — compared verbatim
}

// ParseShape parses a tag into its shape; ok is false for non-version tags like "latest" or "pg14".
func ParseShape(tag string) (Shape, bool) {
	s := Shape{}
	rest := tag
	if strings.HasPrefix(rest, "v") {
		s.prefix = "v"
		rest = rest[1:]
	}
	for {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i == 0 {
			// No digits: not version-shaped for the first component, else the rest (with its ".") is the suffix.
			if len(s.nums) == 0 {
				return Shape{}, false
			}
			s.suffix = "." + rest
			return s, true
		}
		n, err := strconv.Atoi(rest[:i])
		if err != nil {
			return Shape{}, false
		}
		s.nums = append(s.nums, n)
		rest = rest[i:]
		if !strings.HasPrefix(rest, ".") {
			s.suffix = rest
			return s, true
		}
		rest = rest[1:]
	}
}

// Comparable reports whether two shapes have the same prefix, component count and suffix.
func (s Shape) Comparable(o Shape) bool {
	if s.prefix != o.prefix || s.suffix != o.suffix || len(s.nums) != len(o.nums) {
		return false
	}
	return true
}

// Less orders two comparable shapes component-wise numerically.
func (s Shape) Less(o Shape) bool {
	for i := range s.nums {
		if s.nums[i] != o.nums[i] {
			return s.nums[i] < o.nums[i]
		}
	}
	return false
}

// calendarFloor is the lowest first component read as a year, a date or a build number instead of a version.
const calendarFloor = 1000

// sameScheme keeps a version from being compared with a date or build number (ADR-0054).
func (s Shape) sameScheme(o Shape) bool {
	a, b := s.nums[0], o.nums[0]
	if a < calendarFloor && b < calendarFloor {
		return true
	}
	return len(strconv.Itoa(a)) == len(strconv.Itoa(b))
}

// NewerTag returns the highest same-shape tag strictly newer than running, or "".
func NewerTag(running string, tags []string) string {
	return newestTag(running, tags, func(_, _ Shape) bool { return true })
}

// NewerTagInMajor is NewerTag limited to tags that keep running's first component.
func NewerTagInMajor(running string, tags []string) string {
	return newestTag(running, tags, func(cur, s Shape) bool { return s.nums[0] == cur.nums[0] })
}

// newestTag returns the highest tag newer than running among the comparable ones accept keeps, or "".
func newestTag(running string, tags []string, accept func(cur, s Shape) bool) string {
	cur, ok := ParseShape(running)
	if !ok {
		return ""
	}
	best := cur
	bestTag := ""
	for _, t := range tags {
		s, ok := ParseShape(t)
		if !ok || !cur.Comparable(s) || !cur.sameScheme(s) || !accept(cur, s) {
			continue
		}
		if best.Less(s) {
			best = s
			bestTag = t
		}
	}
	return bestTag
}
