package ui

import (
	"net/http"

	"github.com/polandy/skipper-cd/internal/whatsnew"
)

// mainBranch is the one branch whose images count as a release build.
const mainBranch = "main"

// WhatsNew is the release text as one build shows it (docs/dev/whatsnew-spec.md).
type WhatsNew struct {
	text  string
	build string
}

// NewWhatsNew pairs the release text with the build; an image of a feature branch is no release and shows no news.
func NewWhatsNew(text string, b BuildInfo) WhatsNew {
	if b.Branch != "" && b.Branch != mainBranch {
		return WhatsNew{text: text, build: b.Branch}
	}
	return WhatsNew{text: text, build: b.Version}
}

// runningVersion is the plain version, empty when the build is no release.
func (n WhatsNew) runningVersion() string {
	return whatsnew.Show(n.text, n.build, "").Seen
}

// newestVersion is the newest version with points this build has, or empty; a page that saw an older one has news.
func (n WhatsNew) newestVersion() string {
	history := whatsnew.History(n.text, n.build)
	if len(history) == 0 {
		return ""
	}
	return history[0].Version
}

// Handler serves GET /api/whatsnew?seen=<version>: the notice for that seen version, the value to store, and the full list.
func (n WhatsNew) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		news := whatsnew.Show(n.text, n.build, r.URL.Query().Get("seen"))
		news.Releases = emptyNotNull(news.Releases)
		writeJSON(w, struct {
			whatsnew.News
			History []whatsnew.Release `json:"history"`
		}{news, emptyNotNull(whatsnew.History(n.text, n.build))})
	})
}

func emptyNotNull(releases []whatsnew.Release) []whatsnew.Release {
	if releases == nil {
		return []whatsnew.Release{}
	}
	return releases
}
