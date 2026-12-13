# Internal / Contributor Docs

Documentation for people **working on** skipper-cd, not for people **using** it.
These files deliberately live outside `docs/user/` so they are **not** published to the
[user manual](https://polandy.github.io/skipper-cd/) — read them here on GitHub.

- The rule for every ADR: it describes the current decision only. A change is edited into the ADR, never stacked as an amendment; git keeps the history. Releases are bundled weekly.
- [`architecture.md`](architecture.md) — scope, the periphery freeze and the
  rule for the next sink or event field.
- [`adr/`](adr/) — Architecture Decision Records: the design decisions and their
  rationale, one file per decision.
- [`local-ci.md`](local-ci.md) — run the whole CI pipeline locally via the nix
  dev shell + `make ci`.
- [`e2e-tests.md`](e2e-tests.md) — the end-to-end test case IDs; CI checks the test titles against its case lines.
- [`ui-preview.md`](ui-preview.md) — one-command seeded instance for manually
  eyeballing the web UI.
- [`ui-design-concept.md`](ui-design-concept.md) — the binding UI design
  system: tokens, components, patterns, wording, enforcement and the migration
  slices S1–S12.
- [`ui-redesign-plan.md`](ui-redesign-plan.md) — the shared
  row and detail-panel design across the Stacks and Deploys views.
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
- [`service-icons-spec.md`](service-icons-spec.md) — feature spec for service icons.
- [`notification-digest-spec.md`](notification-digest-spec.md) — feature spec:
  one digest per run for successes, alarms still individual.
- [`nixos-drv-change-detection-spec.md`](nixos-drv-change-detection-spec.md) —
  implemented: rebuild a NixOS host only when its system derivation changed.

`../../tools/design-cards/` generates the preview cards for the companion
"skipper-cd Design System" project on claude.ai — see its own README.

The user-facing reference (configuration, deploying, autosync, metrics, state) lives
in [`docs/user/`](../user/) and is published as a MkDocs Material site.
