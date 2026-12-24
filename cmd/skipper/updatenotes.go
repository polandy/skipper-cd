package main

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/notify"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

type noteBuilder interface {
	Build(ctx context.Context, targets []updatenotes.Target) error
}

// updateNotes keeps the update records in line with the update check; a nil one is the feature switched off.
type updateNotes struct {
	cfg     *config.Config
	stacks  func() []config.Stack
	pending func() bool // the stack set is not discovered yet
	running func() map[string]map[string]string
	label   notify.ImageSource
	store   *updatenotes.Store
	builder noteBuilder
	blind   atomic.Bool
}

func buildUpdateNotes(cfg *config.Config, stateDir string, timeout time.Duration, views stackViews, ref *deployerRef) *updateNotes {
	return nil
}

func (n *updateNotes) afterCheck(ctx context.Context, snap *updatecheck.Snapshot, publish func()) {}

func (n *updateNotes) noteBlind() {}

func (n *updateNotes) summary() *updatenotes.Summary { return nil }

func registerUpdateNotesRoute(mux *http.ServeMux, n *updateNotes) {}

func refuseOtherHost(req *http.Request, via []*http.Request) error { return nil }

func updateTargets(snapshot *updatecheck.Snapshot, stacks []config.Stack, cfg *config.Config,
	composeOf func(stack string) (*compose.File, error), labelOf func(stack, service string) (image, label string),
) []updatenotes.Target {
	return nil
}
