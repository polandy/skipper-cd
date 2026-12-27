# Internal / Contributor Docs

Documentation for people **working on** skipper-cd, not for people **using** it.
These files deliberately live outside `docs/user/` so they are **not** published to the
[user manual](https://polandy.github.io/skipper-cd/) — read them here on GitHub.

- The rule for every ADR: it describes the current decision only. A change is edited into the ADR, never stacked as an amendment; git keeps the history. Releases are bundled weekly.
- [`architecture.md`](architecture.md) — scope, the periphery freeze, the
  rule for the next sink or event field, and what each package does.
- [`adr/`](adr/) — Architecture Decision Records: the design decisions and their
  rationale, one file per decision.
- [`local-ci.md`](local-ci.md) — run the whole CI pipeline locally via the nix
  dev shell + `make ci`, and how a change gets to main.
- [`e2e-tests.md`](e2e-tests.md) — the end-to-end test case IDs; CI checks the test titles against its case lines.
- [`ui-preview.md`](ui-preview.md) — one-command seeded instance for manually
  eyeballing the web UI.
- [`ui-design-concept.md`](ui-design-concept.md) — the binding UI design
  system: tokens, components, patterns, wording, enforcement and the migration
  slices S1–S12.
- [`ui-redesign-plan.md`](ui-redesign-plan.md) — the UI's structure in
  outline: the five views, their rows and the shared detail panel.
- [`http-api-spec.md`](http-api-spec.md) — the read-only HTTP JSON API
  reference.
- [`autosync-spec.md`](autosync-spec.md) — autosync and the leave-dirty queue.
- [`stack-roster-spec.md`](stack-roster-spec.md) — the Stacks tab inventory
  view.
- [`stack-discovery-spec.md`](stack-discovery-spec.md) — deriving the stack
  set from the deploy repo.
- [`multi-host-spec.md`](multi-host-spec.md) — multi-host federated UI
  read-data fan-in.
- [`deploy-hooks-spec.md`](deploy-hooks-spec.md) — pre-/post-deploy hooks.
- [`container-logs-spec.md`](container-logs-spec.md) — live container logs in
  the UI.
- [`pwa-spec.md`](pwa-spec.md) — installable PWA shell and its update prompt.
- [`zero-downtime-rollout-spec.md`](zero-downtime-rollout-spec.md) — opt-in
  canary rollout for Traefik-fronted stacks.
- [`traefik-app-links-spec.md`](traefik-app-links-spec.md) — app-link icons
  detected from Traefik labels.
- [`orphan-detection-spec.md`](orphan-detection-spec.md) — detecting compose
  projects skipper no longer manages.
- [`update-notes-spec.md`](update-notes-spec.md) — what an update needs: the
  record, the rules for known images, the model client's request and errors.
- [`update-notes-eval.md`](update-notes-eval.md) — the evaluation set of the
  model part: how an answer is measured, the bar, how to run it, the last run.
- [`service-icons-spec.md`](service-icons-spec.md) — feature spec for service icons.
- [`notification-digest-spec.md`](notification-digest-spec.md) — feature spec:
  one digest per run for successes, alarms still individual.
- [`nixos-drv-change-detection-spec.md`](nixos-drv-change-detection-spec.md) —
  implemented: rebuild a NixOS host only when its system derivation changed.
- [`whatsnew-spec.md`](whatsnew-spec.md) — the release text people see once
  after an update: format, check rules, what the app does.

`../../tools/design-cards/` generates the preview cards for the companion
"skipper-cd Design System" project on claude.ai — see its own README.

The user-facing reference (configuration, deploying, autosync, metrics, state) lives
in [`docs/user/`](../user/) and is published as a MkDocs Material site.

## Where documentation goes

- Don't duplicate doc content. The root `README.md` is a slim landing page (quickstart, features, condensed "How It Works"); the reference lives in `docs/user/` — `docs/user/configuration.md` (config + stack fields + vars_file + icons), `docs/user/nixos.md` (nixos_rebuild + NixOS module + project_directory), `docs/user/docker.md`, `docs/user/metrics.md`, `docs/user/state.md`. Read the relevant page when touching `internal/deploy` or `internal/config`, and keep it in sync. User docs are **terse reference prose**: an example plus short bullets saying what a field does and what it defaults to. The mechanism and the rejected alternatives belong in the ADR — and user pages never link to or cite ADRs (they are not published); explain the behavior inline instead.
- `docs/user/` is published as a MkDocs Material site to GitHub Pages (`mkdocs.yml`, `docs/user/requirements.txt`, `.github/workflows/docs.yml`). The strict build runs in CI and fails on broken links — don't run `mkdocs build` locally; keep nav correct by inspection instead; `make check-doc-links` checks the links and anchors of every markdown file (docs/dev/local-ci.md, "Doc link check"). Nav is hand-written in `mkdocs.yml`. `docs/user/` holds **only** user-facing pages (it is the MkDocs `docs_dir`) — contributor/design docs live in `docs/dev/` (see below) and are **not** published; don't link to them from the user manual. The rare unavoidable cross-repo link out of `docs/user/` (e.g. to `internal/ui/UI_SPEC.md`) must be an absolute GitHub URL, not a `../` path, or strict build breaks. The landing-page screenshots (`docs/user/assets/screenshots/*.png`) are **generated, not committed** — the docs workflow renders them from a seeded instance before `mkdocs build`, so a local strict build needs one `make docs-screenshots` run first (docs/dev/e2e-tests.md §5.1).
- **Binary assets** (ADR-0052): binaries that change often stay out of git history — the docs screenshots are generated (above) and the Playwright visual baselines (`e2e/ui/__screenshots__`) are **Git LFS**-tracked. Write-once binaries (logo, embedded fonts, PWA icons) are committed as normal. `git-lfs` on PATH (`nix develop` has it) is needed to **regenerate** a baseline — `git add` fails without it — and for a pixel-comparing run (`RUN_SNAPSHOTS=1`, the `e2e-ui` CI job); a plain local `make e2e-ui` skips the compares, so pointer files are harmless there.
- **`docs/` has exactly two folders.** `docs/user/` holds user and admin docs (manual, installation, usage, operator configuration); `docs/dev/` holds ADRs, specs, plans, architecture, reviews, mockups and developer runbooks. A new document goes into one of them; when in doubt, `docs/dev/`. No other folders under `docs/`.
- Contributor/design docs live in `docs/dev/` (outside the `docs/user/` MkDocs root, so never published; `docs/dev/README.md` is the index): `docs/dev/adr/` holds Architecture Decision Records (one file per decision — significant design changes need a new ADR; the invariants in `CLAUDE.md` are their enforcement summary), plus feature specs (`docs/dev/autosync-spec.md`, `docs/dev/pwa-spec.md`, `docs/dev/service-icons-spec.md`, `docs/dev/stack-roster-spec.md`), the shared UI design language (`docs/dev/ui-design-concept.md` — **one look and feel across every view: reuse the same components + CSS (badges, bound panels, the log panel, tap-tip bubble, status/health tokens) rather than building parallel ones**; a new badge/chip/panel/row control also answers *which existing element could carry this* and *what comes off* — see its "Budget every addition"; also the row/table/expand-panel conventions), and `docs/dev/e2e-tests.md`. These are for people working on skipper-cd, not users.
