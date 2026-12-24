package relnotes

import (
	"slices"
	"testing"
	"time"
)

// day returns a release published on the n-th day.
func day(tag string, n int) Release {
	return Release{Tag: tag, Published: time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC)}
}

func checkSpan(t *testing.T, all []Release, running, target string, found bool, want ...string) {
	t.Helper()
	span, ok := Span(all, running, target)
	if ok != found || !slices.Equal(tags(span), want) {
		t.Errorf("Span(%s, %s) = %v, %v, want %v, %v", running, target, tags(span), ok, want, found)
	}
}

func TestSpan_BetweenRunningAndTarget(t *testing.T) {
	all := []Release{day("v1.4.0", 4), day("v1.3.0", 3), day("v1.1.0", 1), day("v1.2.0", 2)}
	checkSpan(t, all, "1.1.0", "1.3.0", true, "v1.2.0", "v1.3.0")
	checkSpan(t, all, "1.3.0", "1.3.0", true)
	checkSpan(t, all, "1.3.0", "1.1.0", true)
}

func TestSpan_IgnoresLeadingVAndVariantSuffix(t *testing.T) {
	all := []Release{day("1.22.4", 1), day("1.22.5", 2), day("1.22.6", 3)}
	checkSpan(t, all, "1.22.4-rootless", "1.22.6-rootless", true, "1.22.5", "1.22.6")
	checkSpan(t, all, "v1.22.4", "v1.22.6", true, "1.22.5", "1.22.6")
	checkSpan(t, []Release{day("v2.0.1-alpine", 1)}, "2.0.0-alpine", "2.0.1-alpine", true, "v2.0.1-alpine")
}

func TestSpan_LeavesOutReleasesPublishedAfterTheTarget(t *testing.T) {
	all := []Release{day("v2.11.2", 1), day("v3.0.0", 5), day("v2.11.3", 6), day("v2.11.1", 1)}
	checkSpan(t, all, "v2.11.2", "v3.0.0", true, "v3.0.0")
}

func TestSpan_DropsDraftsAndPrereleases(t *testing.T) {
	draft, pre := day("1.1.0", 2), day("1.2.0", 3)
	draft.Draft, pre.Prerelease = true, true
	all := []Release{draft, pre, day("1.3.0-rc1", 3), day("1.3.0", 4)}
	checkSpan(t, all, "1.0.0", "1.3.0", true, "1.3.0")
	checkSpan(t, all, "1.0.0", "1.2.0", false)
}

func TestSpan_TargetMissing(t *testing.T) {
	all := []Release{day("1.1.0", 9), day("1.2.0", 2), day("1.4.0", 4)}
	checkSpan(t, all, "1.0.0", "1.3.0", false, "1.1.0", "1.2.0")
}

func TestSpan_MultiDigitOrder(t *testing.T) {
	all := []Release{day("2.10.0", 3), day("2.9.0", 2), day("2.8.0", 1)}
	checkSpan(t, all, "2.8.0", "2.10.0", true, "2.9.0", "2.10.0")
	checkSpan(t, all, "2.9.0", "2.10.0", true, "2.10.0")
}

func TestSpan_EmptyListAndUnparseableTags(t *testing.T) {
	checkSpan(t, nil, "1.0", "2.0", false)
	all := []Release{day("latest", 1), day("2", 1), day("1.5.0", 1), day("app-1.5", 1), day("1.5", 2), day("2.0", 3)}
	checkSpan(t, all, "1.0", "2.0", true, "1.5", "2.0")
	checkSpan(t, all, "latest", "2.0", false)
	checkSpan(t, all, "1.0", "latest", false)
	checkSpan(t, all, "1", "2.0", false)
}
