package updatenotes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/imageref"
	"github.com/polandy/skipper-cd/internal/relnotes"
)

const (
	recordMaxAge = 24 * time.Hour // then an unchanged update is rebuilt
	fetchTimeout = 15 * time.Second
	maxFetches   = 40 // calls to Notes per Build
)

const whyNoSource = "No release notes found for this image. skipper tried the image's source label and its list of " +
	"known images. Name a source with release_notes in the stack's entry in Git."

// Target is one update to describe, with what skipper knows locally.
type Target struct {
	Update
	ConfigSource string // release_notes value, may be empty
	SourceLabel  string // org.opencontainers.image.source of the running image, may be empty
	Facts        Facts
}

// Notes fetches release notes.
type Notes interface {
	Releases(ctx context.Context, src relnotes.Source) ([]relnotes.Release, error)
	Page(ctx context.Context, src relnotes.Source, version string) (relnotes.Release, error)
}

// Builder keeps one record per available update; Build is not safe for concurrent use.
type Builder struct {
	notes   Notes
	store   *Store
	sources bool
	now     func() time.Time
	waiting map[string]relnotes.RateLimitedError // by host asked
}

// NewBuilder returns a Builder; with sources false it fetches nothing.
func NewBuilder(notes Notes, store *Store, sources bool, now func() time.Time) *Builder {
	return &Builder{notes: notes, store: store, sources: sources, now: now,
		waiting: map[string]relnotes.RateLimitedError{}}
}

// Build brings the store in line with targets: new records, refreshed ones, gone ones removed.
// It returns the first failed write, joined with the context's error when it was cut off.
func (b *Builder) Build(ctx context.Context, targets []Target) error {
	keys := map[string]bool{}
	for _, t := range targets {
		keys[Key(t.Stack, t.Service)] = true
	}
	writeErr := b.store.Keep(keys)
	// A wait without a time ends with the run that met it.
	maps.DeleteFunc(b.waiting, func(_ string, w relnotes.RateLimitedError) bool { return !w.Until.After(b.now()) })

	fetches := 0
	for _, t := range b.longestUnasked(targets) {
		old, found := b.store.Get(t.Stack, t.Service)
		same := found && old.Running == t.Running && old.Target == t.Target
		if same && !old.FetchOwed && b.now().Sub(old.BuiltAt) < recordMaxAge {
			continue
		}
		r, src := b.draft(t)
		r.TriedAt = old.TriedAt
		var wait relnotes.RateLimitedError
		var waits bool
		if src != nil {
			wait, waits = b.waiting[src.APIHost()]
		}
		switch {
		case src == nil:
		case waits && same:
			continue
		case waits:
			b.failed(&r, *src, wait)
		case fetches < maxFetches:
			fetches++
			r.TriedAt = b.now()
			b.fetch(ctx, &r, *src, t.Facts)
			// A cut-off fetch says nothing about the source.
			if err := ctx.Err(); err != nil {
				return errors.Join(writeErr, err)
			}
		case same:
			continue
		default:
			r.State, r.FetchOwed = StateNotRead, true
		}
		// Another running version means another upgrade: its steps have the same IDs.
		if old.Running == t.Running {
			r.Done = keptTicks(old.Done, r.Steps)
		}
		if err := b.store.Put(r); err != nil && writeErr == nil {
			writeErr = err
		}
	}
	return writeErr
}

// longestUnasked orders targets by the last request made for their service, never-asked ones first.
func (b *Builder) longestUnasked(targets []Target) []Target {
	triedAt := func(t Target) time.Time {
		r, _ := b.store.Get(t.Stack, t.Service)
		return r.TriedAt
	}
	ordered := slices.Clone(targets)
	slices.SortStableFunc(ordered, func(x, y Target) int { return triedAt(x).Compare(triedAt(y)) })
	return ordered
}

// draft is the record as far as it is known without a fetch; src is non-nil when one is needed.
func (b *Builder) draft(t Target) (Record, *relnotes.Source) {
	a := ByRule(t.Update)
	r := Record{
		Stack: t.Stack, Service: t.Service, Image: t.Image, Running: t.Running, Target: t.Target,
		Level: a.Level, Rule: a.Rule, Line: a.Line, Stop: a.Stop, Steps: a.Steps,
		BuiltAt: b.now(),
	}
	switch {
	case a.Rule == ruleRebuilt:
		r.State, r.Why = StateNoNotes, a.Line
	case a.Rule == ruleDowngrade:
		r.State, r.Why = StateUnclear, a.Line
	case !b.sources:
		r.State = stateOfRules(r)
	default:
		if src, ok := sourceOf(t); ok {
			return r, &src
		}
		withoutNotes(&r, whyNoSource)
	}
	return r, nil
}

// sourceOf takes the config's source, else the image label's, else the image's own.
func sourceOf(t Target) (src relnotes.Source, ok bool) {
	if src, ok = relnotes.ParseConfigSource(t.ConfigSource); !ok {
		if src, ok = relnotes.ParseSource(t.SourceLabel); !ok {
			src, ok = relnotes.FromImage(t.Image)
		}
	}
	return src, ok
}

// fetch adds the releases of src to r and settles its state.
func (b *Builder) fetch(ctx context.Context, r *Record, src relnotes.Source, facts Facts) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	var span []relnotes.Release
	var listed bool
	var err error
	if src.Kind == relnotes.KindPage {
		var page relnotes.Release
		page, err = b.notes.Page(ctx, src, pageVersion(r.Target))
		span, listed = []relnotes.Release{page}, true
	} else {
		var all []relnotes.Release
		all, err = b.notes.Releases(ctx, src)
		span, listed = relnotes.Span(all, r.Running, r.Target)
	}
	if err != nil {
		var limited relnotes.RateLimitedError
		if errors.As(err, &limited) {
			b.waiting[src.APIHost()] = limited
		}
		b.failed(r, src, err)
		return
	}

	for _, release := range span {
		words, names := Scan(release.Text, facts)
		r.Releases = append(r.Releases, ReleaseRef{
			Tag: release.Tag, URL: release.URL, Words: words, Names: names, LinkOnly: release.LinkOnly, Cut: release.Cut,
		})
	}
	r.State = stateOfRules(*r)
	if r.State == StateNotRead && !listed {
		r.State = StateUnclear
		r.Why = fmt.Sprintf("%s has no release entry at %s. %s", r.Target, placeOf(src), olderListed(len(r.Releases)))
	}
}

// failed records why there are no releases; only a fetch worth repeating stays owed.
func (b *Builder) failed(r *Record, src relnotes.Source, err error) {
	var limited relnotes.RateLimitedError
	switch {
	case errors.Is(err, relnotes.ErrNotFound):
		withoutNotes(r, fmt.Sprintf("The release list of %s was not found.", placeOf(src)))
		return
	case errors.As(err, &limited):
		r.Why = fmt.Sprintf("%s asks to wait. skipper tries again with a later update check.", limited.Host)
		if !limited.Until.IsZero() {
			until := limited.Until.In(b.now().Location()).Format("15:04")
			r.Why = fmt.Sprintf("%s asks to wait until %s. skipper asks again after that.", limited.Host, until)
		}
	default:
		r.Why = fmt.Sprintf("The release notes could not be fetched: %v.", err)
	}
	r.State, r.FetchOwed = StateNoNotes, true
}

// withoutNotes settles a record that has no releases to show.
func withoutNotes(r *Record, why string) {
	if len(r.Steps) > 0 {
		r.State = StateTodo
		return
	}
	r.State, r.Why = StateNoNotes, why
}

// stateOfRules is the state the rules give without a model.
func stateOfRules(r Record) State {
	switch {
	case len(r.Steps) > 0 || r.Stop != "":
		return StateTodo
	case r.Rule == ruleDatabasePatch:
		return StateNothing
	}
	return StateNotRead
}

func placeOf(src relnotes.Source) string {
	if src.Kind == relnotes.KindPage {
		return src.Host
	}
	return src.Host + "/" + src.Owner + "/" + src.Repo
}

func olderListed(n int) string {
	if n == 1 {
		return "1 older release is listed."
	}
	return fmt.Sprintf("%d older releases are listed.", n)
}

// pageVersion drops a variant such as "-alpine" from an image tag.
func pageVersion(tag string) string {
	core, _, _ := strings.Cut(tag, "-")
	if _, ok := imageref.ParseShape(strings.TrimPrefix(core, "v")); ok {
		return core
	}
	return tag
}

// keptTicks drops the IDs of steps that no longer exist.
func keptTicks(done []string, steps []Step) []string {
	return slices.DeleteFunc(done, func(id string) bool {
		return !slices.ContainsFunc(steps, func(s Step) bool { return s.ID == id })
	})
}
