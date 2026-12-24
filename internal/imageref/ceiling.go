package imageref

import (
	"fmt"
	"strconv"
	"strings"
)

// Ceiling is an exclusive upper bound for version tags, written "<17" or "<2.5".
type Ceiling struct {
	nums []int
}

// ParseCeiling reads "<" followed by a dotted numeric version.
func ParseCeiling(text string) (Ceiling, error) {
	version, ok := strings.CutPrefix(text, "<")
	if !ok {
		return Ceiling{}, ceilingError(text)
	}
	var c Ceiling
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.ParseUint(part, 10, 31)
		if err != nil {
			return Ceiling{}, ceilingError(text)
		}
		c.nums = append(c.nums, int(n))
	}
	return c, nil
}

func ceilingError(text string) error {
	return fmt.Errorf("%q is not a ceiling; write \"<\" and a version, such as \"<17\" or \"<2.5\"", text)
}

// String returns the ceiling as it is written in the config, such as "<17".
func (c Ceiling) String() string {
	parts := make([]string, len(c.nums))
	for i, n := range c.nums {
		parts[i] = strconv.Itoa(n)
	}
	return "<" + strings.Join(parts, ".")
}

// Allows reports whether tag lies below the ceiling, a missing component counting as 0; a tag that is no version is allowed.
func (c Ceiling) Allows(tag string) bool {
	s, ok := ParseShape(tag)
	if !ok {
		return true
	}
	for i := range max(len(s.nums), len(c.nums)) {
		if t, limit := component(s.nums, i), component(c.nums, i); t != limit {
			return t < limit
		}
	}
	return false
}

// component returns nums[i], or 0 past its end.
func component(nums []int, i int) int {
	if i < len(nums) {
		return nums[i]
	}
	return 0
}
