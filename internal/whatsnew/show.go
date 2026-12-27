package whatsnew

import (
	"slices"
	"strings"
)

const (
	noticeReleases = 3
	noticePoints   = 3
)

// Release is one version's points in the default language.
type Release struct {
	Version string  `json:"version"`
	Points  []Point `json:"points"`
}

// News is what to show a person after an update.
type News struct {
	// Releases is the notice, newest first; empty means no notice.
	Releases []Release `json:"releases"`
	// Seen is the value to store: at once without a notice, else when the person closes it
	// or opens the full list. Empty means store nothing.
	Seen string `json:"seen"`
}

// Show decides the notice from the file, the running version and the person's seen version.
func Show(text, running, seen string) News {
	v, err := runningVersion(running)
	if err != nil {
		return News{Seen: seen}
	}
	s, err := ParseVersion(seen)
	if err != nil {
		return News{Seen: v.String()}
	}
	if s.Compare(v) >= 0 {
		return News{Seen: seen}
	}
	doc, err := Parse(text)
	if err != nil {
		return News{Seen: seen} // kept, so a fixed build still shows it
	}
	news := News{Seen: v.String()}
	for _, r := range releases(doc, s, v) {
		if len(news.Releases) == noticeReleases {
			break
		}
		r.Points = r.Points[:min(len(r.Points), noticePoints)]
		news.Releases = append(news.Releases, r)
	}
	return news
}

// History is every release with points up to the running version, newest first.
func History(text, running string) []Release {
	v, err := runningVersion(running)
	if err != nil {
		return nil
	}
	doc, err := Parse(text)
	if err != nil {
		return nil
	}
	return releases(doc, Version{}, v)
}

// A build version may carry a "v"; "dev" and branch names are no version.
func runningVersion(s string) (Version, error) {
	return ParseVersion(strings.TrimPrefix(s, "v"))
}

// releases lists the sections with points in (after, upTo].
func releases(doc Doc, after, upTo Version) []Release {
	sections := slices.Clone(doc.Sections)
	slices.SortStableFunc(sections, func(a, b Section) int { return b.Version.Compare(a.Version) })
	var out []Release
	for _, s := range sections {
		points := s.Points[doc.Languages[0]]
		if len(points) == 0 || s.Version.Compare(after) <= 0 || s.Version.Compare(upTo) > 0 {
			continue
		}
		out = append(out, Release{Version: s.Version.String(), Points: points})
	}
	return out
}
