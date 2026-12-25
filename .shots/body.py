import json
last = None
for line in open('/home/worker/.claude/projects/-home-worker-dev-worktrees-skipper-cd-133-logs-and-setup-are/cc6f5dc5-7696-4b43-8a9f-e87b2ea9e6f9.jsonl'):
    d = json.loads(line)
    c = d.get('message', {}).get('content')
    if not isinstance(c, list): continue
    for x in c:
        if x.get('type') == 'tool_use' and x.get('name') == 'mcp__fanin__fanin_push' and x['input'].get('body'):
            last = x['input']['body']
print(last)
