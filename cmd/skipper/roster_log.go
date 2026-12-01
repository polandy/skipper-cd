package main

import (
	"log/slog"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/prettylog"
)

// logStackRoster logs the effective stack set, minus the disabled ones; callers guard it with a sync.Once.
func logStackRoster(stacks []config.Stack, disabled []string) {
	slog.Info(prettylog.MsgStacksResolved, "stacks", len(stacks))
	for _, s := range stacks {
		slog.Info(prettylog.MsgStackDiscovered,
			"stack", s.Name,
			"pre_deploy_hooks", len(s.Hooks.PreDeploy),
			"post_deploy_hooks", len(s.Hooks.PostDeploy),
			"watch_dirs", s.WatchDirs,
		)
	}
	if len(disabled) > 0 {
		slog.Info(prettylog.MsgStacksDisabled, "stacks", disabled)
	}
}
