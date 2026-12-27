package whatsnew

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The release text check, rules R1 to R5 of docs/dev/whatsnew-spec.md.

const (
	maxPoints   = 5
	maxRunes    = 160
	maxSections = 20
	skillHint   = " (see the whatsnew skill: /whatsnew)"
)

// tree is what the check reads of one commit; text is empty when the file is not there.
type tree struct{ text, changelog, manifest string }

var changelogVersionRE = regexp.MustCompile(`^###? \[?(\d+\.\d+\.\d+)(?:\]|\s|$)`)

// changelogOfReleases maps each released version to whether it lists Features.
func changelogOfReleases(changelog string) map[Version]bool {
	out := map[Version]bool{}
	var current *Version
	for _, line := range strings.Split(changelog, "\n") {
		line = strings.TrimSpace(line)
		if m := changelogVersionRE.FindStringSubmatch(line); m != nil {
			current = nil
			if v, err := ParseVersion(m[1]); err == nil {
				current = &v
				out[v] = false
			}
			continue
		}
		if current != nil && line == "### Features" {
			out[*current] = true
		}
	}
	return out
}

func manifestVersion(manifest string) (Version, error) {
	var m map[string]string
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		return Version{}, fmt.Errorf(".release-please-manifest.json: %w", err)
	}
	v, err := ParseVersion(m["."])
	if err != nil {
		return Version{}, fmt.Errorf(".release-please-manifest.json: key \".\": %w", err)
	}
	return v, nil
}

// check returns one message per breach; base is nil outside a feature branch.
func check(head tree, base *tree) []string {
	var problems []string
	report := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...)+skillHint)
	}
	doc, err := Parse(head.text)
	if err != nil {
		report("R1: %v", err)
		return problems
	}
	released, err := manifestVersion(head.manifest)
	if err != nil {
		report("%v", err)
		return problems
	}
	log := changelogOfReleases(head.changelog)
	checkContent(doc, report)
	checkOrder(doc, released, report)
	for _, s := range doc.Sections {
		if _, ok := log[s.Version]; !ok && s.Version.Compare(released) <= 0 {
			report("R3: whatsnew.md has a section %s, which CHANGELOG.md never released; rename it to the released version", s.Version)
		}
	}
	checkFeatures(doc, released, log, report)
	if base != nil && base.text != "" {
		checkFrozen(doc, *base, report)
	}
	return problems
}

type reporter func(format string, args ...any)

func checkContent(doc Doc, report reporter) {
	for _, s := range doc.Sections {
		if s.NothingVisible != "" {
			continue
		}
		for _, lang := range doc.Languages {
			points, ok := s.Points[lang]
			switch {
			case !ok:
				report("R1: section %s has no \"### %s\" block", s.Version, lang)
				continue
			case len(points) == 0 || len(points) > maxPoints:
				report("R1: section %s has %d points in %q; write 1 to %d", s.Version, len(points), lang, maxPoints)
			case len(points) != len(s.Points[doc.Languages[0]]):
				report("R1: section %s needs the same number of points in every language", s.Version)
			}
			for _, p := range points {
				if n := utf8.RuneCountInString(p.Title + " " + p.Text); n > maxRunes {
					report("R1: section %s: %q has %d characters before the place; at most %d", s.Version, p.Title, n, maxRunes)
				}
			}
		}
	}
	if len(doc.Sections) > maxSections {
		report("R1: whatsnew.md keeps %d sections; delete from %s upwards", maxSections, doc.Sections[len(doc.Sections)-1].Version)
	}
}

func checkOrder(doc Doc, released Version, report reporter) {
	var pending []string
	for i, s := range doc.Sections {
		if i > 0 && s.Version.Compare(doc.Sections[i-1].Version) >= 0 {
			report("R2: section %s is out of order; newest first, each version once", s.Version)
		}
		if s.Version.Compare(released) > 0 {
			pending = append(pending, s.Version.String())
		}
	}
	if len(pending) > 1 {
		report("R2: sections %s are all above the released %s; keep one pending section", strings.Join(pending, ", "), released)
	}
}

func hasSection(doc Doc, v Version) bool {
	return slices.ContainsFunc(doc.Sections, func(s Section) bool { return s.Version == v })
}

func checkFeatures(doc Doc, released Version, log map[Version]bool, report reporter) {
	if released.Compare(doc.Since) < 0 {
		return
	}
	features, ok := log[released]
	switch {
	case !ok:
		report("R4: CHANGELOG.md has no section for the released %s", released)
	case features && !hasSection(doc, released):
		report("R4: whatsnew.md has no section for %s, which CHANGELOG.md lists with Features; write points or \"nothing visible: <reason>\"", released)
	}
}

func checkFrozen(doc Doc, base tree, report reporter) {
	old, err := Parse(base.text)
	if err != nil {
		report("R5: the base's whatsnew.md cannot be read: %v", err)
		return
	}
	released, err := manifestVersion(base.manifest)
	if err != nil {
		report("R5: base: %v", err)
		return
	}
	log := changelogOfReleases(base.changelog)
	isFrozen := func(v Version) bool {
		_, ok := log[v]
		return ok && v.Compare(released) <= 0
	}
	if doc.Since != old.Since {
		report("R5: \"since:\" moved from %s to %s; it is frozen", old.Since, doc.Since)
	}
	removed := false // only the oldest may go, so nothing may follow a removed section
	for _, was := range old.Sections {
		i := slices.IndexFunc(doc.Sections, func(s Section) bool { return s.Version == was.Version })
		switch {
		case !isFrozen(was.Version):
		case i < 0:
			removed = true
			if len(doc.Sections) < maxSections {
				report("R5: section %s is released and frozen; only the oldest may go, once %d are left", was.Version, maxSections)
				return
			}
		case removed:
			report("R5: an older section than %s is kept but a newer one is gone; released sections are frozen", was.Version)
			return
		case !reflect.DeepEqual(doc.Sections[i], was):
			report("R5: section %s is released and frozen; correct it with a new point", was.Version)
		}
	}
	for _, s := range doc.Sections {
		demanded := s.Version == released && log[released] // what R4 asks for on a red main
		if isFrozen(s.Version) && !hasSection(old, s.Version) && !demanded {
			report("R5: section %s is new, but that version is already released", s.Version)
		}
	}
}
