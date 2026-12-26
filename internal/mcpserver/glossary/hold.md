# Held changes

A change whose new version failed after it started (`up`, the health gate, a post_deploy hook, a rollout cutover) is held: skipper does not redeploy the same inputs on every tick. The stack stays on the version the rollback restored, or on the failed one when rollback is disabled. While held, its changed dependents are `blocked`.

A hold is released only by:

- a new push that changes the stack's tracked inputs: compose file, env files, vars file, watched directories, Dockerfiles, its config;
- a retry (`POST /api/stacks/<name>/retry`, or the retry button in the UI): one more attempt of the held change, held again if it fails; refused while autosync is paused for the stack, and used up without a deploy while a dependency blocks it;
- a revert in Git to the last deployed inputs: skipper first converges the containers with one `docker compose up -d --remove-orphans` of the recorded version, keeping the hold if that `up` fails;
- removing the stack from the deploy repo.

A failure before any container was touched (pre_deploy hook, pull, build) is not held at once: it is retried after 5 minutes, then after 10, and the third consecutive failure of the same inputs becomes an ordinary hold. While it waits, the stack shows `backoff` and `retry_at`; a push, a revert or removal ends the wait.

Skipper only deploys from Git: the fix for a held change is a commit (a fix or a revert) in the deploy repo, or a retry when the cause was outside the change.
