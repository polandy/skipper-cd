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

// NewerTag returns the highest same-shape tag strictly newer than running, or "".
func NewerTag(running string, tags []string) string {
	cur, ok := ParseShape(running)
	if !ok {
		return ""
	}
	best := cur
	bestTag := ""
	for _, t := range tags {
		s, ok := ParseShape(t)
		if !ok || !cur.Comparable(s) {
			continue
		}
		if best.Less(s) {
			best = s
			bestTag = t
		}
	}
	return bestTag
}
