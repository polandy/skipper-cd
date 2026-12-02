# Deploy event statuses

- `deploying`: a deploy of the stack is in progress. It is live only and ends in one of the terminal statuses below.
- `success`: the new version is up and, when the stack is health-gated, verified healthy. The stack's recorded version moved to this commit.
- `failed`: the deploy did not apply. A failure before any container was touched (pre_deploy hook, pull, build) is retried after 5, then 10 minutes and held after the third attempt; a failure after start is held at once.
- `skipped`: nothing the stack tracks changed, or the change is held. It is live only and never enters history or the audit log.
- `rolled_back`: the new version failed after it started, and the previous compose file was restored from the commit the stack last ran. The change is held until a new push, a retry or a revert.
- `rolled_back_unhealthy`: the new version failed, the restored version was unhealthy too, and one roll forward to the new version failed again. No version is verified healthy, so it needs attention now.
- `queued`: the change is waiting because autosync is paused for this stack or globally. It deploys when autosync is resumed.
- `healed`: self-heal brought drifted containers back to the recorded version with a corrective `up`. It never applies a queued or held change.
- `heal_exhausted`: self-heal used up its attempts for this outage and stopped trying. The containers stay as they are until the next deploy or a manual fix.
- `blocked`: a dependency of the stack failed, is held or has a config error, so the stack was not deployed in this run. It deploys once the dependency succeeds.
- `held`: the stack's change is held after a failure and its inputs still match the failed ones. It is live only; see skipper://glossary/hold for what releases it.
- `removed`: the stack's directory left the deploy repo, so skipper forgot its hashes. Its containers keep running as an orphaned project.

System phases use reserved stack names: `_nixos` (the nixos-rebuild before the stacks), `_config` (the host or repo config failed to load), `_project_dir` (the fast-forward of a project directory checkout was refused).
