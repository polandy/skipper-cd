package webhook

import (
	"context"
	"net/http"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
)

// HandlerWithLauncher is Handler with the launcher of the background deploy injected.
func HandlerWithLauncher(runCtx context.Context, cfg *config.Config, deployer deployTrigger, launch func(name string, fn func())) http.HandlerFunc {
	return newHandler(runCtx, cfg, deployer, newLogThrottle(time.Now, rejectLogBurst, rejectLogWindow), launch)
}
