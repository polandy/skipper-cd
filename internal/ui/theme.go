package ui

import (
	"encoding/base64"

	"github.com/polandy/skipper-cd/internal/uitheme"
)

// themeIdentity holds the few colours needed outside the page CSS: the favicon and the PWA meta/manifest colours.
type themeIdentity struct {
	darkMantle, darkBase, darkText, darkAccent, darkSuccess string
	lightBase, lightText, lightAccent, lightSuccess         string
}

var themeIdentities = map[string]themeIdentity{
	uitheme.ThemeCatppuccin: {
		darkMantle: "#181825", darkBase: "#1e1e2e", darkText: "#cdd6f4", darkAccent: "#fab387", darkSuccess: "#94e2d5",
		lightBase: "#eff1f5", lightText: "#4c4f69", lightAccent: "#fe640b", lightSuccess: "#179299",
	},
	uitheme.ThemeNord: {
		darkMantle: "#2e3440", darkBase: "#3b4252", darkText: "#eceff4", darkAccent: "#88c0d0", darkSuccess: "#a3be8c",
		lightBase: "#eceff4", lightText: "#2e3440", lightAccent: "#4c6f96", lightSuccess: "#4c8f6b",
	},
	uitheme.ThemeSolarized: {
		darkMantle: "#002b36", darkBase: "#073642", darkText: "#93a1a1", darkAccent: "#268bd2", darkSuccess: "#2aa198",
		lightBase: "#fdf6e3", lightText: "#586e75", lightAccent: "#268bd2", lightSuccess: "#2aa198",
	},
	uitheme.ThemeGruvbox: {
		darkMantle: "#282828", darkBase: "#32302f", darkText: "#ebdbb2", darkAccent: "#fe8019", darkSuccess: "#8ec07c",
		lightBase: "#fbf1c7", lightText: "#3c3836", lightAccent: "#af3a03", lightSuccess: "#427b58",
	},
	uitheme.ThemeRosePine: {
		darkMantle: "#191724", darkBase: "#1f1d2e", darkText: "#e0def4", darkAccent: "#c4a7e7", darkSuccess: "#9ccfd8",
		lightBase: "#fffaf3", lightText: "#575279", lightAccent: "#907aa9", lightSuccess: "#56949f",
	},
	uitheme.ThemeFlake: {
		darkMantle: "#14181f", darkBase: "#1a1f28", darkText: "#e4eaf2", darkAccent: "#7ebae4", darkSuccess: "#3ddc84",
		lightBase: "#f2f4f6", lightText: "#14181f", lightAccent: "#5277c3", lightSuccess: "#12794a",
	},
}

// themeIdentityFor falls back to Catppuccin for an unknown name.
func themeIdentityFor(name string) themeIdentity {
	if id, ok := themeIdentities[name]; ok {
		return id
	}
	return themeIdentities[uitheme.ThemeCatppuccin]
}

// faviconSVG renders the small ship mark, thickened to read at 16 px; its dark variant follows the OS preference, not the toggle.
func faviconSVG(id themeIdentity) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">` +
		`<style>svg{color:` + id.lightText + `}.a{fill:` + id.lightAccent + `}.b{fill:` + id.lightSuccess + `}` +
		`@media(prefers-color-scheme:dark){svg{color:` + id.darkText + `}.a{fill:` + id.darkAccent + `}.b{fill:` + id.darkSuccess + `}}</style>` +
		`<path d="M5 43 H59 L49 55 H15 Z" stroke="currentColor" stroke-width="6" stroke-linejoin="round"/>` +
		`<rect class="a" x="10" y="24" width="20" height="12" rx="3"/>` +
		`<rect x="36" y="26" width="16" height="8" rx="2" stroke="currentColor" stroke-width="4"/>` +
		`<rect class="b" x="22" y="8" width="20" height="12" rx="3"/>` +
		`</svg>`
}

// faviconDataURI returns the theme's favicon as a base64 data: URI.
func faviconDataURI(name string) string {
	svg := faviconSVG(themeIdentityFor(name))
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
}
