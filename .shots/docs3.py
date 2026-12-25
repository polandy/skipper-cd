def edit(p, pairs):
    s=open(p).read()
    for a,b in pairs:
        assert s.count(a)==1,(p,a)
        s=s.replace(a,b)
    open(p,'w').write(s)
def block(p, start, end, new):
    s=open(p).read()
    i=s.index(start); j=s.index(end,i)
    s=s[:i]+new+s[j:]
    open(p,'w').write(s)

edit('docs/dev/ui-design-concept.md', [
("pattern (health pill / hooks badge)", "pattern (health pill)"),
("""prevent. (Example: deploy hooks (ADR-0038) added a badge, a bound panel, and a
log *without* new component CSS — the badge mirrors the health pill, the panel
is variant A, and the log is the container-logs panel in a second mode.)""", """prevent. (Example: deploy hooks (ADR-0038) state their commands on the stack's
Setup tab and show a running hook's output in the container-logs panel in a
second mode.)"""),
("""**tabs** — Containers · History · Triggers — whose panes
are the same health, history and change-detection panels without their own card
chrome.""", """**tabs** — Containers · History · Logs · Setup, always
these four — whose panes are the health panel, the history panel, the embedded
container log and the stack's setup in words, without their own card
chrome."""),
])
block('docs/dev/deploy-hooks-spec.md', "1. **Defined — a hooks badge.**", "   Clicking it opens" if False else "2. **Running — a live phase", """1. **Defined — the Setup tab.** The stack page's Setup tab lists the
   `pre_deploy` then `post_deploy` command lines verbatim (**Before a deploy**,
   **After a deploy**). **Source (decided): the full commands ride inline on the
   `stacks` snapshot's roster entry** — `hooks: {pre_deploy: [...],
   post_deploy: [...]}`, omitted when none — so the tab needs no fetch and no
   endpoint.
""")
edit('docs/dev/deploy-hooks-spec.md', [("`post_deploy hook`), the hooks badge on that row pulses \"active\", and the phase", "`post_deploy hook`), the open stack's Setup tab and row pulse, and the phase")])
edit('docs/dev/zero-downtime-rollout-spec.md', [("""2. **Roster badge.** A small "rollout" marker on the
   stack cell for stacks with a `rollout` block, panel listing the rolled
   services — mirrors the hooks badge. *Built:* the `rollout` roster-entry field
   and the `rollout-badge` head action + `rollout-panel` (UI_SPEC.md §
   Zero-downtime rollout).""", """2. **Rolled services.** The stack page lists the services a `rollout` block
   cuts over. *Built:* the `rollout` roster-entry field and the Setup tab's
   **Rollout without downtime** row (UI_SPEC.md § Zero-downtime rollout).""")])
block('docs/dev/adr/0038-pre-post-deploy-hooks.md', "1. A **hooks badge** on the stack cell", "2. A **running-hook phase**", """1. The stack page's **Setup tab** lists the configured commands; commands ride
   **inline** on the `stacks` roster snapshot, so it needs no fetch and no new
   endpoint.
""")
edit('docs/dev/container-logs-spec.md', [("""- **Stacks view** — per **stack** on the card head (merged); per **container**
  on each container row.""", """- **Stacks view** — per **stack** in the **Logs** tab of the stack page
  (merged, embedded); each container row's button switches to that tab with the
  one service selected.""")])
edit('docs/user/configuration.md', [("""In the web UI, a stack with hooks shows a **hook badge** on its row (in both the Activity and Stacks views) with a `pre+post` count — click it to see the configured commands. While a deploy runs a hook,""", """In the web UI, the **Setup** tab of a stack lists the configured commands. While a deploy runs a hook,""")])

p='docs/dev/e2e-tests.md'
edit(p, [
("""With a row's panel open on its Triggers tab,""", """With a row's panel open on its Setup tab,"""),
])
