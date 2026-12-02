# ADR-0035: The web UI is self-contained: assets served same-origin from the embedded FS

Status: accepted
Date: 2026-07-18

## Context

The UI first shipped as one embedded `index.html` holding CSS, JS and base64-inlined fonts. The fonts alone were ~45 % of the file and diffs of markup, styling and script all drowned in each other; the inline script was also opted out of linting and unit tooling.

The constraint worth keeping is not "one file" but **self-contained**: no build step, no bundler, no external or CDN or npm runtime dependency, works offline.

## Decision

The UI ships entirely inside the binary and is served same-origin. It may comprise many embedded assets, each served from `internal/ui`'s embedded FS.

- **Fonts** are real `static/fonts/*.woff2` files behind a scoped `FontsHandler` (`GET /fonts/`, `StripPrefix`, explicit `font/woff2` type, immutable long cache), preloaded in the head and part of the service worker's app shell ([ADR-0018](0018-pwa-installable-ui.md)). PWA icons are likewise served by their own scoped handler.
- **The shell** is `static/index.html` (markup only); the stylesheet is `static/app.css`. The pre-paint theme script is the file `static/app-prepaint.js`, because the CSP forbids inline script ([ADR-0067](0067-csp-and-host-allowlist.md)).
- **The app is plain-script files in a fixed load order**, no bundler, all declared in one `appScripts` table in `static.go`. `embed` takes `static/app-*.js`, `ScriptHandler(name)` serves any registered name, and `IndexHandler` and `ServiceWorkerHandler` render the `<script>` tags and the `SHELL` entries from the table. A test pins the table to the files on disk, so an unregistered view file fails the build instead of silently not loading. (The glob also embeds the unserved `*.test.js` files; the cost is a few KB.)
- **Two pure layers come first**, so a `node --test` unit layer can import them: `app-helpers.js` (DOM-free helpers, exposed as globals) and `app-render.js` (pure HTML-string renderers; `escapeHtml` is string replacement, and `renderCommitHead` takes the forge base as a parameter rather than reading module state).
- **The rest is cut by view, not by kind**, the way the Go packages are cut by feature area. A classic script's top-level `let` is visible to every other script, which would hide coupling, so the files share one namespace object: `app-state.js` defines `window.App`, with `App.state` holding every SSE snapshot the views read (written only by the stream dispatcher) and `App.resolve` the per-host resolvers. Each view file (`app-chrome.js`, `app-panels.js`, `app-detail.js`, `app-hosts.js`, `app-roster.js`, `app-deploys.js`, `app-autosync.js`, `app-logs.js`, `app-clog.js`) attaches its API as `App.<view>` from a module IIFE and never reads another file's variables, so every cross-file access is a greppable `App.x.y`. A view's load-time statements are its `init()`, called from one bootstrap in `app-stream.js` (loaded last), which is also the SSE dispatcher; the app's start sequence is written down in that one place.
- Prettier and ESLint run as dev-only dependencies scoped to `internal/ui/static`; `app.css` and `index.html` are excluded to keep their hand-tuned style. Nothing of that is shipped in the binary.

Rejected: prefixed globals for the view files (bundler-free too, but the shared state is the whole difficulty and globals hide it).

## Consequences

- `index.html` stays small markup; CSS and script diffs are readable on their own and reachable by lint and unit tooling.
- Still fully offline: `go build` embeds every asset, nothing is fetched cross-origin, and preload plus the service worker cache keep font loading out of the visual snapshots.
- A new view is one file plus one line in the `appScripts` table.
- `CLAUDE.md` and `internal/ui/UI_SPEC.md` state the self-contained definition.
