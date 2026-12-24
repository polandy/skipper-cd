package updatenotes

import (
	"fmt"
	"slices"
	"strings"
)

// quoteReasons starts every reason that says a statement had no passage in the notes.
const quoteReasons = "quote "

// Verdict computes State and Why from the record; it never reads model output.
func Verdict(rec Record) (State, string) {
	if len(rec.Steps) > 0 {
		return StateTodo, ""
	}
	if why := whyUnclear(rec); why != "" {
		return StateUnclear, why
	}
	return StateNothing, ""
}

// whyUnclear names the first thing that keeps a record without steps from being "nothing to do".
func whyUnclear(rec Record) string {
	failed, reason := failedReleases(rec.Dropped)
	read, leftOut, flagged := 0, 0, 0
	for _, r := range rec.Releases {
		switch {
		case r.Read:
			read++
		case !r.LinkOnly && !slices.Contains(failed, r.Tag):
			leftOut++
			if len(r.Words) > 0 {
				flagged++
			}
		}
	}
	unproven := 0
	for _, d := range rec.Dropped {
		if strings.HasPrefix(d.Reason, quoteReasons) {
			unproven++
		}
	}
	linkOnly := slices.IndexFunc(rec.Releases, func(r ReleaseRef) bool { return r.LinkOnly })
	cut := slices.IndexFunc(rec.Releases, func(r ReleaseRef) bool { return r.Cut })

	switch {
	case len(failed) > 0:
		return fmt.Sprintf("%d of %d release notes were read and name no step. %s could not be read: %s.",
			read, len(rec.Releases), oneOr(len(failed)), reason)
	case leftOut > 0:
		return fmt.Sprintf("%d of %d release notes were read. The others were left out by the limit; %d of them %s upgrade words.",
			read, len(rec.Releases), flagged, plural(flagged, "contains", "contain"))
	case linkOnly >= 0:
		return fmt.Sprintf("The notes of %s are only a link, no text. skipper does not follow it.", rec.Releases[linkOnly].Tag)
	case cut >= 0:
		return fmt.Sprintf("The notes of %s were cut at the size limit.", rec.Releases[cut].Tag)
	case unproven > 0:
		return fmt.Sprintf("The model named %d %s without a passage from the notes. %s dropped; read the notes yourself.",
			unproven, plural(unproven, "thing", "things"), plural(unproven, "It was", "They were"))
	case !slices.ContainsFunc(rec.Releases, func(r ReleaseRef) bool { return isTarget(r, rec.Target) }):
		return fmt.Sprintf("There are no release notes of %s, so what it asks for is not known.", rec.Target)
	}
	return ""
}

// failedReleases lists the tags of the releases that could not be read, with the first reason.
func failedReleases(dropped []Dropped) (tags []string, reason string) {
	for _, d := range dropped {
		switch d.Reason {
		case reasonBadForm, reasonNoAnswer, reasonNoText:
			if !slices.Contains(tags, d.Text) {
				tags = append(tags, d.Text)
			}
			if reason == "" {
				reason = d.Reason
			}
		}
	}
	return tags, reason
}

// isTarget reports whether r is the release of the target tag, whose variant ("-alpine") does not count.
func isTarget(r ReleaseRef, target string) bool {
	v := versionOf(target)
	return r.Tag == target || v != nil && compareVersions(versionOf(r.Tag), v) == 0
}

func oneOr(n int) string {
	if n == 1 {
		return "One"
	}
	return fmt.Sprint(n)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
