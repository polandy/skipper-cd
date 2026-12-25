exec(open('.shots/resolve.py').read().split("d = 'internal/ui/static/'")[0])
run('internal/ui/static/app-render.test.js', [lambda o, t: "  assert.match(html, /data-jump-view=\"stacks\" data-jump-stack=\"web\"[\\s\\S]*Show in Stacks/);\n"])
run('e2e/ui/tests/us-jump.spec.ts', [lambda o, t: t])
def ubc(o, t):
    return ("    expect(await headActions(page, 'web')).toEqual(['app-link-btn', 'detail-close']);\n\n"
            "    await rosterRow(page, 'api').click();\n"
            "    await expect(panel(page, 'api')).toBeVisible();\n"
            "    expect(await headActions(page, 'api')).toEqual(['detail-close']);\n")
run('e2e/ui/tests/ubc-stack-detail.spec.ts', [ubc])
def ual(o, t):
    return t.replace('(Triggers tab)', '(Setup tab)')
def ubc3(o, t):
    return ("- **UBC3 — One order for the head.** `web`'s actions read app link · close, in\n"
            "  DOM order, once the app-link poll has landed (the positive signal the\n"
            "  comparison waits on); `api`'s read close — an action that does not apply is\n"
            "  absent.\n")
run('docs/dev/e2e-tests.md', [ual, ubc3])
def headspec(o, t):
    a = o.index('**always in this order**')
    s = o[:a] + o[a:].replace(' · **Show in Deploys** (`jump-btn`, the [cross-view jump](#cross-view-stack-jump); own stacks only)', '')
    s = s.replace('Labelled [buttons](#buttons) (secondary; **Show in …** and the icon-only close are ghost)', 'Labelled [buttons](#buttons) (secondary; the icon-only close is ghost)')
    assert 'Show in' not in s, s
    return s
def peers(o, t):
    s = o.replace('the head has no Show in Deploys and the verdict no action', 'the verdict has no action')
    assert s != o
    return s
run('internal/ui/UI_SPEC.md', [headspec, peers])
