package relnotes

import (
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/imageref"
)

// Span returns the releases after running up to target, oldest first; targetFound is false when no release is the target.
func Span(all []Release, runningTag, targetTag string) (span []Release, targetFound bool) {
	running, _, okRunning := imageVersion(runningTag)
	target, variant, okTarget := imageVersion(targetTag)
	if !okRunning || !okTarget || !running.Comparable(target) {
		return nil, false
	}

	type versioned struct {
		release Release
		version imageref.Shape
	}
	var between []versioned
	var targetPublished time.Time
	for _, r := range all {
		v, ok := releaseVersion(r.Tag, variant)
		if r.Draft || r.Prerelease || !ok || !v.Comparable(target) {
			continue
		}
		if !v.Less(target) && !target.Less(v) {
			targetFound = true
			if r.Published.After(targetPublished) {
				targetPublished = r.Published
			}
		}
		if running.Less(v) && !target.Less(v) {
			between = append(between, versioned{r, v})
		}
	}

	// A release published after the target's is a later patch of an old line, which nobody passes through.
	if !targetPublished.IsZero() {
		between = slices.DeleteFunc(between, func(b versioned) bool { return b.release.Published.After(targetPublished) })
	}
	slices.SortStableFunc(between, func(a, b versioned) int {
		switch {
		case a.version.Less(b.version):
			return -1
		case b.version.Less(a.version):
			return 1
		}
		return 0
	})
	for _, b := range between {
		span = append(span, b.release)
	}
	return span, targetFound
}

// imageVersion splits an image tag into its version, without a leading "v", and its variant ("alpine").
func imageVersion(tag string) (imageref.Shape, string, bool) {
	core, variant, _ := strings.Cut(strings.TrimPrefix(tag, "v"), "-")
	shape, ok := imageref.ParseShape(core)
	return shape, variant, ok
}

// releaseVersion reads a release tag, which may or may not repeat the image's variant.
func releaseVersion(tag, variant string) (imageref.Shape, bool) {
	tag = strings.TrimPrefix(tag, "v")
	if variant != "" {
		tag = strings.TrimSuffix(tag, "-"+variant)
	}
	return imageref.ParseShape(tag)
}
