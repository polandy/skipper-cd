package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"github.com/polandy/skipper-cd/internal/uitheme"
	"github.com/polandy/skipper-cd/internal/whatsnew"
)

const newsText = `# What's new
languages: en
since: 0.47.0

## 0.50.0
### en
- **Later.** Not out yet. ` + "`everywhere`" + `

## 0.49.0
nothing visible: internals

## 0.48.0
### en
- **P1.** One. ` + "`Stacks > a stack`" + `
- **P2.** Two. ` + "`everywhere`" + `
- **P3.** Three. ` + "`everywhere`" + `
- **P4.** Four. ` + "`everywhere`" + `

## 0.47.0
### en
- **First.** Text. ` + "`More`" + `
`

type newsAnswer struct {
	Releases []whatsnew.Release `json:"releases"`
	Seen     *string            `json:"seen"`
	History  []whatsnew.Release `json:"history"`
}

func askNews(t *testing.T, text string, b BuildInfo, seen string) (newsAnswer, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/whatsnew?seen="+url.QueryEscape(seen), nil)
	NewWhatsNew(text, b).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	var got newsAnswer
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return got, body
}

func TestWhatsNewHandler_AnswersTheNoticeTheSeenValueAndTheFullList(t *testing.T) {
	got, _ := askNews(t, newsText, BuildInfo{Version: "0.49.0"}, "0.46.0")
	if len(got.Releases) != 2 || got.Releases[0].Version != "0.48.0" || len(got.Releases[0].Points) != 3 {
		t.Errorf("releases = %+v, want 0.48.0 with three points, then 0.47.0", got.Releases)
	}
	if len(got.History) != 2 || len(got.History[0].Points) != 4 {
		t.Errorf("history = %+v, want both releases with every point", got.History)
	}
	if got.Seen == nil || *got.Seen != "0.49.0" {
		t.Errorf("seen = %v, want 0.49.0", got.Seen)
	}
}

func TestWhatsNewHandler_JSONShape(t *testing.T) {
	const text = "# What's new\nlanguages: en\nsince: 0.47.0\n\n## 0.47.0\n### en\n- **First.** Text. `More`\n"
	const release = `[{"version":"0.47.0","points":[{"title":"First.","text":"Text.","place":"More"}]}]`
	for name, tc := range map[string]struct {
		build      BuildInfo
		seen, want string
	}{
		"news":         {BuildInfo{Version: "0.47.0"}, "0.46.0", `{"releases":` + release + `,"seen":"0.47.0","history":` + release + "}\n"},
		"first use":    {BuildInfo{Version: "0.47.0"}, "", `{"releases":[],"seen":"0.47.0","history":` + release + "}\n"},
		"main image":   {BuildInfo{Version: "0.47.0", Branch: "main"}, "", `{"releases":[],"seen":"0.47.0","history":` + release + "}\n"},
		"local build":  {BuildInfo{Version: "dev"}, "", `{"releases":[],"seen":"","history":[]}` + "\n"},
		"branch image": {BuildInfo{Version: "0.47.0", Branch: "feat/x"}, "0.46.0", `{"releases":[],"seen":"0.46.0","history":[]}` + "\n"},
	} {
		if _, body := askNews(t, text, tc.build, tc.seen); body != tc.want {
			t.Errorf("%s: body = %s want %s", name, body, tc.want)
		}
	}
}

var bakedNews = regexp.MustCompile(`data-version="([^"]*)" data-whatsnew="([^"]*)"`)

func bakedNewsOf(t *testing.T, text string, b BuildInfo) (running, newest string) {
	t.Helper()
	rec := httptest.NewRecorder()
	IndexHandler(uitheme.ThemeCatppuccin, false, NewWhatsNew(text, b)).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	m := bakedNews.FindStringSubmatch(rec.Body.String())
	if m == nil {
		t.Fatal("served HTML misses data-version and data-whatsnew")
	}
	return m[1], m[2]
}

func TestIndexHandler_BakesInTheRunningVersionAndTheNewestOneWithNews(t *testing.T) {
	for name, tc := range map[string]struct {
		text            string
		build           BuildInfo
		running, newest string
	}{
		"release with points":        {newsText, BuildInfo{Version: "0.48.0"}, "0.48.0", "0.48.0"},
		"release with nothing new":   {newsText, BuildInfo{Version: "v0.49.0"}, "0.49.0", "0.48.0"},
		"release before the file":    {newsText, BuildInfo{Version: "0.46.0"}, "0.46.0", ""},
		"file that cannot be read":   {"garbage", BuildInfo{Version: "0.48.0"}, "0.48.0", ""},
		"local build":                {newsText, BuildInfo{Version: "dev"}, "", ""},
		"image of a feature branch":  {newsText, BuildInfo{Version: "0.48.0", Branch: "feat/x"}, "", ""},
		"image of the main branch":   {newsText, BuildInfo{Version: "0.48.0", Branch: "main"}, "0.48.0", "0.48.0"},
		"no build identity and text": {"", BuildInfo{}, "", ""},
	} {
		if running, newest := bakedNewsOf(t, tc.text, tc.build); running != tc.running || newest != tc.newest {
			t.Errorf("%s: baked %q and %q, want %q and %q", name, running, newest, tc.running, tc.newest)
		}
	}
}

// The page shows the strip when seen < data-whatsnew; that must be the answer Show gives.
func TestIndexHandler_TheBakedVersionDecidesAsShowDoes(t *testing.T) {
	due := 0
	for _, running := range []string{"0.46.0", "0.47.0", "0.47.1", "0.48.0", "0.49.0", "0.50.0", "0.100.0"} {
		_, baked := bakedNewsOf(t, newsText, BuildInfo{Version: running})
		for _, seen := range []string{"0.9.0", "0.46.0", "0.47.0", "0.47.5", "0.48.0", "0.49.0", "0.50.0", "0.100.0"} {
			s, err := whatsnew.ParseVersion(seen)
			if err != nil {
				t.Fatal(err)
			}
			newest, err := whatsnew.ParseVersion(baked)
			strip := err == nil && s.Compare(newest) < 0
			if notice := len(whatsnew.Show(newsText, running, seen).Releases) > 0; strip != notice {
				t.Errorf("running %s, seen %s: strip %v, Show %v", running, seen, strip, notice)
			}
			if strip {
				due++
			}
		}
	}
	if due == 0 {
		t.Error("no pair was due; the comparison proves nothing")
	}
}
