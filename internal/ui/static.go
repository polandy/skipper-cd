package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"slices"
	"strings"
)

//go:embed static/index.html static/app.css static/app-*.js static/manifest.webmanifest static/sw.js static/icons static/fonts
var staticFS embed.FS

// prepaintScript applies a saved theme before first paint, so the CSP can forbid inline script (ADR-0067).
const prepaintScript = "app-prepaint"

// appScripts is the one load order of the app scripts: index.html, the service worker and the routes all follow it.
var appScripts = []string{
	"app-helpers",
	"app-render",
	"app-state",
	"app-chrome",
	"app-panels",
	"app-detail",
	"app-hosts",
	"app-roster",
	"app-deploys",
	"app-autosync",
	"app-logs",
	"app-clog",
	"app-now",
	"app-updates",
	"app-needs",
	"app-whatsnew",
	"app-stream",
}

// Scripts returns the app script names in load order, each served at /<name>.js.
func Scripts() []string {
	return slices.Clone(appScripts)
}

// scriptTags renders the <script> tags index.html loads, in load order.
func scriptTags() string {
	paths := scriptPaths(appScripts)
	for i, p := range paths {
		paths[i] = `<script src="` + p + `"></script>`
	}
	return strings.Join(paths, "\n")
}

// scriptPaths renders names as served paths ("/app-x.js"), in order.
func scriptPaths(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "/" + n + ".js"
	}
	return out
}

// IndexHandler serves the UI page with the theme, theme switcher and release news baked in once at construction.
func IndexHandler(theme string, themeSwitcher bool, news WhatsNew) http.Handler {
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		panic(err) // staticFS embeds static/index.html at compile time, so this cannot fail.
	}
	id := themeIdentityFor(theme)
	switcher := "off"
	if themeSwitcher {
		switcher = "on"
	}
	body := string(data)
	body = strings.ReplaceAll(body, "__UI_THEME__", theme)
	body = strings.ReplaceAll(body, "__THEME_SWITCHER__", switcher)
	body = strings.ReplaceAll(body, "__VERSION__", news.runningVersion())
	body = strings.ReplaceAll(body, "__NEWEST_NEWS__", news.newestVersion())
	body = strings.ReplaceAll(body, "__FAVICON_URI__", faviconDataURI(theme))
	body = strings.ReplaceAll(body, "__THEME_COLOR_DARK__", id.darkBase)
	body = strings.ReplaceAll(body, "__THEME_COLOR_LIGHT__", id.lightBase)
	body = strings.ReplaceAll(body, "__APP_SCRIPTS__", scriptTags())
	asset := newStaticAsset("text/html; charset=utf-8", []byte(body))
	return http.HandlerFunc(asset.ServeHTTP)
}

// ManifestHandler serves the PWA manifest; its colours follow the theme's dark variant, as a manifest cannot use media queries.
func ManifestHandler(theme string) http.Handler {
	data, err := staticFS.ReadFile("static/manifest.webmanifest")
	if err != nil {
		panic(err) // staticFS embeds static/manifest.webmanifest at compile time, so this cannot fail.
	}
	id := themeIdentityFor(theme)
	body := string(data)
	body = strings.ReplaceAll(body, "__THEME_COLOR__", id.darkBase)
	body = strings.ReplaceAll(body, "__BACKGROUND_COLOR__", id.darkMantle)
	out := []byte(body)
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		_, _ = w.Write(out)
	})
}

// BuildInfo is the build identity shown in the UI header; Branch and Commit may be empty.
type BuildInfo struct {
	Version string
	Branch  string
	Commit  string
}

// CacheID is the service worker cache identity; it includes Commit since feature-branch builds share a semver.
func (b BuildInfo) CacheID() string {
	if b.Commit == "" {
		return b.Version
	}
	return b.Version + "-" + b.Commit
}

// ServiceWorkerHandler serves /sw.js with the cache id baked in, no-cache so updates propagate.
func ServiceWorkerHandler(b BuildInfo) http.Handler {
	data, err := staticFS.ReadFile("static/sw.js")
	if err != nil {
		panic(err) // staticFS embeds static/sw.js at compile time, so this cannot fail.
	}
	shell := scriptPaths(append([]string{prepaintScript}, appScripts...))
	for i, p := range shell {
		shell[i] = "  '" + p + "',"
	}
	body := strings.ReplaceAll(string(data), "__VERSION__", b.CacheID())
	out := []byte(strings.ReplaceAll(body, "  '__APP_SHELL_SCRIPTS__',", strings.Join(shell, "\n")))
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(out)
	})
}

// ScriptHandler serves GET /<name>.js no-cache, in lockstep with the shell.
func ScriptHandler(name string) http.Handler {
	if name != prepaintScript && !slices.Contains(appScripts, name) {
		panic("ui: unregistered script " + name)
	}
	data, err := staticFS.ReadFile("static/" + name + ".js")
	if err != nil {
		panic(err) // staticFS embeds static/app-*.js at compile time, so this cannot fail.
	}
	asset := newStaticAsset("text/javascript; charset=utf-8", data)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		asset.ServeHTTP(w, r)
	})
}

// AppCSSHandler serves GET /app.css no-cache, in lockstep with the shell.
func AppCSSHandler() http.Handler {
	data, err := staticFS.ReadFile("static/app.css")
	if err != nil {
		panic(err) // staticFS embeds static/app.css at compile time, so this cannot fail.
	}
	asset := newStaticAsset("text/css; charset=utf-8", data)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		asset.ServeHTTP(w, r)
	})
}

// IconsHandler serves the PWA icons under /icons/, scoped to static/icons so it can never reach the app shell.
func IconsHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static/icons")
	if err != nil {
		panic(err) // staticFS embeds static/icons at compile time, so this cannot fail.
	}
	return http.StripPrefix("/icons/", http.FileServerFS(sub))
}

// FontsHandler serves the embedded fonts under /fonts/, scoped like IconsHandler; Go's mime table lacks woff2, and fonts are content-stable, so immutable.
func FontsHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static/fonts")
	if err != nil {
		panic(err) // staticFS embeds static/fonts at compile time, so this cannot fail.
	}
	fileServer := http.StripPrefix("/fonts/", http.FileServerFS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Content-Type", "font/woff2")
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fileServer.ServeHTTP(w, r)
	})
}
