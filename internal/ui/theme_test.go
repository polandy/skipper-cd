package ui

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/uitheme"
)

// Each side is asserted against ValidThemes: a theme the config accepts without a palette would serve an unstyled UI.

func TestThemeIdentityFor_CoversEveryBuiltInTheme(t *testing.T) {
	for _, theme := range uitheme.ValidThemes {
		t.Run(theme, func(t *testing.T) {
			id, ok := themeIdentities[theme]
			if !ok {
				t.Fatalf("no themeIdentity for built-in theme %q — themeIdentityFor would silently fall back to Catppuccin", theme)
			}
			v := reflect.ValueOf(id)
			for i := range v.NumField() {
				if v.Field(i).String() == "" {
					t.Errorf("themeIdentity[%q].%s is empty", theme, v.Type().Field(i).Name)
				}
			}
		})
	}
}

func TestThemeIdentityFor_FallsBackForUnknownTheme(t *testing.T) {
	if got := themeIdentityFor("monokai"); got != themeIdentities[uitheme.ThemeCatppuccin] {
		t.Errorf("themeIdentityFor(unknown) = %+v, want the Catppuccin identity", got)
	}
}

func TestStylesheet_DefinesAPaletteForEveryBuiltInTheme(t *testing.T) {
	sheet := embeddedAsset(t, "static/app.css")

	for _, theme := range uitheme.ValidThemes {
		t.Run(theme, func(t *testing.T) {
			for _, variant := range []string{"", ".light"} {
				if !declaresToken(sheet, theme, variant, "--raw-accent:") {
					t.Errorf("app.css has no palette block declaring --raw-accent for %q%s", theme, variant)
				}
				// --host-5 is checked so a truncated host slot set fails too.
				if !declaresToken(sheet, theme, variant, "--host-5:") {
					t.Errorf("app.css defines no --host-0…5 slots for %q%s", theme, variant)
				}
			}
		})
	}
}

func TestIndexHTML_OffersEveryBuiltInThemeInThePaletteMenu(t *testing.T) {
	html := embeddedAsset(t, "static/index.html")

	for _, theme := range uitheme.ValidThemes {
		if !strings.Contains(html, `data-theme-choice="`+theme+`"`) {
			t.Errorf("the palette menu has no data-theme-choice for built-in theme %q", theme)
		}
	}
}

// The primary mark's thin hull and wave blur into mush at 16-32 px.
func TestFaviconSVG_DrawsTheSmallMarkNotTheHeaderLogo(t *testing.T) {
	favicon := faviconSVG(themeIdentityFor(uitheme.ThemeCatppuccin))
	_, header, found := strings.Cut(embeddedAsset(t, "static/index.html"), `<div class="brand-icon"`)
	header, _, closed := strings.Cut(header, "</svg>")
	if !found || !closed {
		t.Fatal("index.html has no brand-icon <svg> to compare against")
	}

	if reflect.DeepEqual(markGeometry(favicon), markGeometry(header)) {
		t.Error("the favicon draws the header's primary mark; want the small-size variant")
	}
	if strings.Contains(favicon, "opacity") {
		t.Error("the favicon still draws the half-opacity wave")
	}
}

func TestPWAIconSources_DrawTheFaviconMark(t *testing.T) {
	want := markGeometry(faviconSVG(themeIdentityFor(uitheme.ThemeCatppuccin)))
	for _, name := range []string{"static/pwa-icon.svg", "static/pwa-icon-maskable.svg"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		if got := markGeometry(string(data)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s shapes = %q, want the favicon's %q", name, got, want)
		}
	}
}

var (
	markShape     = regexp.MustCompile(`<(?:path|rect)\b[^>]*>`)
	geometryAttrs = regexp.MustCompile(`\b(?:d|x|y|width|height|rx|stroke-width)="[^"]*"`)
)

// markGeometry lists each shape's geometry without colour, skipping a full-size background rect.
func markGeometry(svg string) []string {
	var shapes []string
	for _, el := range markShape.FindAllString(svg, -1) {
		if strings.Contains(el, `width="512"`) || strings.Contains(el, `width="64"`) {
			continue
		}
		shapes = append(shapes, strings.Join(geometryAttrs.FindAllString(el, -1), " "))
	}
	return shapes
}

func embeddedAsset(t *testing.T, name string) string {
	t.Helper()
	data, err := staticFS.ReadFile(name)
	if err != nil {
		t.Fatalf("reading the embedded %s: %v", name, err)
	}
	return string(data)
}

// declaresToken searches every rule selecting the theme, since the palette is split across several blocks.
func declaresToken(sheet, theme, variant, token string) bool {
	selector := `:root[data-theme="` + theme + `"]` + variant + ` {`
	for i := 0; ; {
		start := strings.Index(sheet[i:], selector)
		if start < 0 {
			return false
		}
		start += i
		end := strings.Index(sheet[start:], "}")
		if end < 0 {
			return false
		}
		if strings.Contains(sheet[start:start+end], token) {
			return true
		}
		i = start + len(selector)
	}
}
