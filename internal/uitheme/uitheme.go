// Package uitheme holds the UI theme constants as a leaf package shared by config and ui.
package uitheme

import "slices"

// Built-in UI theme names accepted by ui_theme.
const (
	ThemeCatppuccin = "catppuccin"
	ThemeNord       = "nord"
	ThemeSolarized  = "solarized"
	ThemeGruvbox    = "gruvbox"
	ThemeRosePine   = "rose-pine"
	ThemeFlake      = "flake"
)

// ValidThemes lists every built-in palette, in the order shown in docs.
var ValidThemes = []string{ThemeCatppuccin, ThemeNord, ThemeSolarized, ThemeGruvbox, ThemeRosePine, ThemeFlake}

// HostColorCount must match HOST_COLOR_COUNT in app-helpers.js and the data-host-color rules in app.css.
const HostColorCount = 6

// IsValidTheme reports whether name is a recognised built-in palette.
func IsValidTheme(name string) bool {
	return slices.Contains(ValidThemes, name)
}
