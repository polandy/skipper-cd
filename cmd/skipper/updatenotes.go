package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/imageref"
	"github.com/polandy/skipper-cd/internal/llm"
	"github.com/polandy/skipper-cd/internal/notify"
	"github.com/polandy/skipper-cd/internal/regularfile"
	"github.com/polandy/skipper-cd/internal/relnotes"
	"github.com/polandy/skipper-cd/internal/ui"
	"github.com/polandy/skipper-cd/internal/updatecheck"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

const (
	updateNotesStateFile = "update-notes.yaml"
	releaseNotesTimeout  = 15 * time.Second
	maxRedirects         = 10      // net/http's own limit, which CheckRedirect replaces
	maxEnvKeyFileBytes   = 1 << 20 // as much of an env file as a deploy reads
)

type noteBuilder interface {
	Build(ctx context.Context, targets []updatenotes.Target) error
	Texts(ctx context.Context, t updatenotes.Target) ([]updatenotes.Note, error)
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
	queue   *updatenotes.Queue // nil without a model
	changed func()             // publishes the stacks state; set by startReader
}

func buildUpdateNotes(cfg *config.Config, stateDir string, timeout time.Duration, views stackViews, ref *deployerRef) *updateNotes {
	if cfg.UpdateCheckInterval() <= 0 {
		return nil
	}
	store := updatenotes.OpenStore(filepath.Join(stateDir, updateNotesStateFile))
	client := relnotes.New(newReleaseNotesHTTPClient())
	return &updateNotes{
		cfg:     cfg,
		stacks:  views.effective,
		pending: views.discoveryPending,
		running: func() map[string]map[string]string { return ref.get().CurrentRunningImages() },
		label:   notify.DockerImageSource(command.NewShellRunner(timeout)),
		store:   store,
		builder: updatenotes.NewBuilder(client, store, cfg.UpdateNotesSources(), time.Now),
	}
}

func newReleaseNotesHTTPClient() *http.Client {
	return &http.Client{Timeout: releaseNotesTimeout, CheckRedirect: refuseOtherHost}
}

// startReader keeps onChange and, with a configured model, builds the queue and runs it in loops.
func (n *updateNotes) startReader(ctx context.Context, loops *bgLoops, onChange func()) {
	if n == nil {
		return
	}
	n.changed = onChange
	url, model, ok := n.cfg.UpdateNotesModel()
	if !ok {
		return
	}
	n.queue = updatenotes.NewQueue(updatenotes.QueueConfig{
		Model:     newChatter(url, model, n.cfg.UpdateNotesTimeout()),
		ModelName: model,
		Store:     n.store,
		Notes:     n.textsOf,
		ReadAhead: n.cfg.UpdateNotesReadAhead(),
		Timeout:   n.cfg.UpdateNotesTimeout(),
		OnChange:  onChange,
		Now:       time.Now,
	})
	loops.Go("update-notes-reader", func() { n.queue.Run(ctx) })
}

// textsOf fetches the notes of a record again and collects the stack's names for the model.
func (n *updateNotes) textsOf(ctx context.Context, rec updatenotes.Record) ([]updatenotes.Note, updatenotes.Facts, error) {
	running := n.running()
	update := &updatecheck.Snapshot{Stacks: map[string]map[string]updatecheck.ServiceUpdate{
		rec.Stack: {rec.Service: {Running: rec.Running, Latest: rec.Target}},
	}}
	targets := updateTargets(update, n.stacks(), n.cfg, n.composeOf, func(stack, service string) (string, string) {
		return n.labelOf(ctx, running[stack][service])
	})
	if len(targets) == 0 {
		return nil, updatenotes.Facts{}, fmt.Errorf("%s has no running image", updatenotes.Key(rec.Stack, rec.Service))
	}
	notes, err := n.builder.Texts(ctx, targets[0])
	return notes, targets[0].Facts, err
}

// chatter asks the model with a time limit per request.
type chatter struct {
	client  *llm.Client
	timeout time.Duration
}

// newChatter is the model at url as the reading asks it.
func newChatter(url, model string, timeout time.Duration) updatenotes.Chatter {
	// No client timeout: each call has its own.
	return chatter{client: llm.New(url, model, &http.Client{CheckRedirect: refuseOtherHost}), timeout: timeout}
}

func (c chatter) Chat(ctx context.Context, system, user string, schema json.RawMessage) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	answer, err := c.client.Chat(ctx, llm.Request{
		Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
		Schema:   schema,
	})
	return answer.Content, err
}

// afterCheck publishes the check's result, rebuilds the records and publishes again.
func (n *updateNotes) afterCheck(ctx context.Context, snap *updatecheck.Snapshot, publish func()) {
	publish()
	if n == nil {
		return
	}
	// A cut-off or blind check misses updates, and Build would drop their records and ticks.
	if blind := n.blind.Swap(false); blind || n.pending() || ctx.Err() != nil || snap == nil {
		return
	}
	stacks := n.stacks()
	running := n.running()
	targets := updateTargets(n.withFailed(snap, running), stacks, n.cfg, n.composeOf, func(stack, service string) (string, string) {
		return n.labelOf(ctx, running[stack][service])
	})
	if err := n.builder.Build(ctx, targets); err != nil {
		slog.Error("update notes build failed", "err", err)
	}
	if n.queue != nil {
		n.queue.AfterBuild(n.store.All())
	}
	publish()
}

// noteBlind marks the running check as blind when it asks about a stack before discovery.
func (n *updateNotes) noteBlind() {
	if n != nil && n.pending() {
		n.blind.Store(true)
	}
}

// withFailed adds back the recorded update of each service whose check failed and still runs the same tag.
func (n *updateNotes) withFailed(snap *updatecheck.Snapshot, running map[string]map[string]string) *updatecheck.Snapshot {
	out := map[string]map[string]updatecheck.ServiceUpdate{}
	for stack, services := range snap.Stacks {
		out[stack] = maps.Clone(services)
	}
	for stack, services := range snap.Failed {
		for service := range services {
			record, ok := n.store.Get(stack, service)
			_, tag, _ := imageref.Split(running[stack][service])
			if _, found := out[stack][service]; found || !ok || cmp.Or(tag, imageref.DefaultTag) != record.Running {
				continue
			}
			upd := updatecheck.ServiceUpdate{Running: record.Running, Latest: record.Target}
			if record.Target == record.Running {
				upd = updatecheck.ServiceUpdate{Running: record.Running, Rebuilt: true}
			}
			if out[stack] == nil {
				out[stack] = map[string]updatecheck.ServiceUpdate{}
			}
			out[stack][service] = upd
		}
	}
	return &updatecheck.Snapshot{Stacks: out}
}

func (n *updateNotes) composeOf(stack string) (*compose.File, error) {
	return compose.ParseRecorded(filepath.Join(n.cfg.StacksBaseDir, stack, compose.FileName))
}

// labelOf returns the running image's repository and its source label, both "" without a running image.
func (n *updateNotes) labelOf(ctx context.Context, ref string) (image, label string) {
	if ref == "" {
		return "", ""
	}
	image, _, _ = imageref.Split(ref)
	label, err := n.label(ctx, ref)
	if err != nil {
		slog.Debug("read image source label", "image", ref, "err", err)
		return image, ""
	}
	return image, label
}

// summary is what rides the stacks state.
func (n *updateNotes) summary() *updatenotes.Summary {
	if n == nil {
		return nil
	}
	_, model, _ := n.cfg.UpdateNotesModel()
	summary := updatenotes.Summarize(n.store.All(), model)
	if n.queue != nil {
		return summary.WithProgress(n.queue.Progress)
	}
	return summary
}

func registerUpdateNotesRoute(mux *http.ServeMux, n *updateNotes) {
	if n != nil {
		mux.Handle("GET /api/v1/update-notes/{stack}/{service}", updatenotes.Handler(n.store))
		mux.Handle("POST /api/update-notes/{stack}/{service}/read", ui.RequireSameOrigin(updatenotes.ReadHandler(n.queue)))
		mux.Handle("POST /api/update-notes/{stack}/{service}/cancel", ui.RequireSameOrigin(updatenotes.CancelHandler(n.queue)))
		mux.Handle("POST /api/update-notes/{stack}/{service}/steps/{id}", ui.RequireSameOrigin(updatenotes.TickHandler(n.store, func() { n.changed() })))
	}
}

// refuseOtherHost keeps a release list request on the host it was made to.
func refuseOtherHost(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if from := via[0].URL.Host; req.URL.Host != from {
		return fmt.Errorf("redirect from %s to another host %s refused", from, req.URL.Host)
	}
	return nil
}

// updateTargets turns the check's result into one target per update, ordered by stack and service.
func updateTargets(snapshot *updatecheck.Snapshot, stacks []config.Stack, cfg *config.Config,
	composeOf func(stack string) (*compose.File, error), labelOf func(stack, service string) (image, label string),
) []updatenotes.Target {
	var targets []updatenotes.Target
	for _, stack := range slices.Sorted(maps.Keys(snapshot.Stacks)) {
		file, err := composeOf(stack)
		if err != nil {
			slog.Debug("update notes without compose facts", "stack", stack, "err", err)
		}
		var envKeys []string
		if i := slices.IndexFunc(stacks, func(s config.Stack) bool { return s.Name == stack }); i >= 0 {
			envKeys = envFileKeys(stacks[i].EnvFiles)
		}
		for _, service := range slices.Sorted(maps.Keys(snapshot.Stacks[stack])) {
			image, label := labelOf(stack, service)
			if image == "" {
				continue
			}
			upd := snapshot.Stacks[stack][service]
			t := updatenotes.Target{
				Update: updatenotes.Update{
					Stack: stack, Service: service, Image: image, Running: upd.Running, Target: targetTag(upd),
				},
				ConfigSource: cfg.ReleaseNotesFor(stacks, stack, service),
				SourceLabel:  label,
			}
			if file != nil {
				t.Siblings = siblingImages(file, service)
				t.Facts = updatenotes.FactsOf(file, service, envKeys)
			}
			targets = append(targets, t)
		}
	}
	return targets
}

// targetTag prefers a major version to the applicable update; a rebuilt tag is its own target.
func targetTag(u updatecheck.ServiceUpdate) string {
	switch {
	case u.Latest != "" && u.Latest != u.InMajor:
		return u.Latest
	case u.InMajor != "":
		return u.InMajor
	}
	return u.Running
}

func siblingImages(file *compose.File, service string) []string {
	var images []string
	for _, name := range slices.Sorted(maps.Keys(file.Services)) {
		if image := file.Services[name].Image; name != service && image != "" {
			images = append(images, image)
		}
	}
	return images
}

// envFileKeys reads the keys of the env files; a value never leaves this function.
func envFileKeys(paths []string) []string {
	var keys []string
	for _, path := range paths {
		data, err := regularfile.ReadFile(path, maxEnvKeyFileBytes, regularfile.FollowLinks)
		if err != nil {
			slog.Debug("update notes without env file keys", "path", path, "err", err)
			continue
		}
		var open byte // the quote of a value that goes on in the next line
		for line := range strings.Lines(string(data)) {
			line = strings.TrimSpace(line)
			if open != 0 {
				if closesQuote(line, open) {
					open = 0
				}
				continue
			}
			key, value, found := strings.Cut(line, "=")
			if !found || strings.HasPrefix(key, "#") {
				continue
			}
			keys = append(keys, key)
			value = strings.TrimSpace(value)
			if value != "" && (value[0] == '"' || value[0] == '\'') && !closesQuote(value[1:], value[0]) {
				open = value[0]
			}
		}
	}
	return keys
}

// closesQuote reports whether s holds the quote, not counting a backslash-escaped one.
func closesQuote(s string, quote byte) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case quote:
			return true
		}
	}
	return false
}
