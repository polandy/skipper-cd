import re
M = re.compile(r'^<<<<<<< HEAD\n(.*?)^=======\n(.*?)^>>>>>>> origin/main\n', re.S | re.M)
def run(path, fns):
    s = open(path).read()
    it = iter(fns)
    s, n = M.subn(lambda m: next(it)(m.group(1), m.group(2)), s)
    assert n == len(fns), (path, n)
    open(path, 'w').write(s)
d = 'internal/ui/static/'

def css(ours, theirs):
    a = theirs.index('  .hooks-badge {')
    b = theirs.index('  /* Running-hook phase sub-label')
    c = theirs.index('  /* Bound hooks panel')
    return theirs[:a] + theirs[b:c]
run(d + 'app.css', [css])

run(d + 'app-helpers.test.js', [lambda o, t: o + '});\n\n' + t])

def fetch_only(o, t):
    return t[:t.index('  function hooksFor(stack) {')]
def history(o, t):
    return t[:t.index('  // Change-detection panel')] + o
def exports(o, t):
    return '    fetchDeployDiff,\n    historyView,\n'
run(d + 'app-panels.js', [fetch_only, history, exports])

def head(o, t):
    return ('// Head: icon, name, host chip, badge, meta, then actions in the order Open app · Logs · Show in Stacks · close.\n'
            '// m: stack, host, badge, meta, links, logs, logHost (peer name, streams via the primary\'s proxy), jump.\n')
run(d + 'app-render.js', [head])

run(d + 'app-roster.js', [
    lambda o, t: '    historyView,\n' + o,
    lambda o, t: o,
    lambda o, t: '        return createAuditPanel(c.stack, c.peer, c.history, c.host);\n' + o[o.index('      case STACK_TAB.logs:'):],
])
