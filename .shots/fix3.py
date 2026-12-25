def sub(path, old, new):
    s = open(path).read()
    assert s.count(old) == 1, (path, old, s.count(old))
    open(path, 'w').write(s.replace(old, new))
u = 'e2e/ui/tests/ubc-stack-detail.spec.ts'
s = open(u).read()
a = s.index("test('UBC7: the facts")
h = s.rindex("startOptions: { stacks: ['api'], healthPoll: 1, initialHealth: { api: HEALTHY } },", 0, a)
old = "initialHealth: { api: HEALTHY } },"
i = s.index(old, h)
s = s[:i] + "initialHealth: { api: HEALTHY }, appLinks: { api: ['api.e2e.test'] } }," + s[i+len(old):]
open(u, 'w').write(s)
sub(u, "    await expect(p.locator('.dp-actions .btn-lbl').first()).toBeHidden();\n    const vw",
       "    await expect(p.locator('[data-testid=\"app-link-btn\"]')).toBeVisible();\n    await expect(p.locator('.dp-actions .btn-lbl').first()).toBeHidden();\n    const vw")
d = 'e2e/ui/tests/ud-chrome.spec.ts'
sub(d, "      updateCheck: { tags: { old: ['1.0.0', '1.1.0'] }, digest: PHONE_REGISTRY_DIGEST },\n    },\n  });\n\n  type Page",
       "      updateCheck: { tags: { old: ['1.0.0', '1.1.0'] }, digest: PHONE_REGISTRY_DIGEST },\n      appLinks: { old: ['old.e2e.test'] },\n    },\n  });\n\n  type Page")
sub(d, "// A stack without logs, hooks or links has no action beside close.", "// A stack without links has no action beside close.")
sub(d, "    const old = page.locator('[data-testid=\"detail-panel\"][data-stack=\"old\"]');\n",
       "    const old = page.locator('[data-testid=\"detail-panel\"][data-stack=\"old\"]');\n    await expect(old.locator('[data-testid=\"app-link-btn\"]')).toBeVisible();\n")
