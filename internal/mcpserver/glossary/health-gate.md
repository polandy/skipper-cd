# Health gate

A stack is health gated when it sets `deploy_health_check`, or when any service in its compose file has a `healthcheck:` (unless the stack has `on_demand_containers` or sets `deploy_health_check: false`). After `up`, skipper waits until every service is `running` (no healthcheck) or `healthy` (with one); an optional HTTP probe must then answer 2xx.

The wait budget is the slowest healthcheck's `start_period + (retries + 1) × interval + timeout`, with Docker's defaults for omitted fields (interval 30s, timeout 30s, retries 3), and at least 60 seconds. An explicit `timeout_seconds` replaces it.

The wait ends in one of three ways:

- ready: the deploy succeeds;
- decided failure: a container turns unhealthy or exits non-zero, or the probe fails. The previous version is restored and checked by the same gate (`rolled_back`);
- still starting when the budget runs out: the deploy is `failed` and held, not rolled back, since the new version may only be slow. A retry releases it once the stack is healthy.

When the restored version is unhealthy too, skipper rolls forward once to the new version and runs the full gate again. If that fails as well, the deploy is `rolled_back_unhealthy`: no version is verified healthy.
