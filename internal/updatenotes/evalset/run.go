package evalset

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/relnotes"
	"github.com/polandy/skipper-cd/internal/updatenotes"
)

// configSource makes the Builder ask for the releases, which come from the case.
const configSource = "https://github.com/eval/cases"

// Run answers every case the way production does: the rules, the release list, then the model.
func Run(ctx context.Context, chatter updatenotes.Chatter, cases []Case) Report {
	var report Report
	for _, c := range cases {
		report.Results = append(report.Results, runCase(ctx, chatter, c))
	}
	return report
}

func runCase(ctx context.Context, chatter updatenotes.Chatter, c Case) Result {
	res := Result{ID: c.ID, Layer: c.Layer, Injection: len(c.Expect.MustNot) > 0}
	if c.Layer != LayerRules {
		res.Required = len(c.Expect.Must)
		if c.Expect.Stop != "" {
			res.Required++
		}
	}

	draft, facts, err := draftRecord(ctx, c)
	if err != nil {
		res.Err = err
		return res
	}
	res.Releases = len(draft.Releases)
	res.RuleRight = c.Expect.Verdict.allows(string(draft.State)) && (c.Layer != LayerRules || draft.Stop == c.Expect.Stop)

	if c.Layer == LayerRules {
		res.settle(draft, c.Expect)
		res.Right = res.RuleRight
		return res
	}
	counted := &counter{chatter: chatter}
	rec, err := updatenotes.Read(ctx, counted, draft, facts, notesOf(c), nil)
	res.Requests, res.Took = len(counted.took), counted.took
	if err != nil {
		res.Err = err
		return res
	}
	res.settle(rec, c.Expect)
	res.score(rec, c.Expect)
	return res
}

// settle takes the verdict of rec.
func (r *Result) settle(rec updatenotes.Record, want Expect) {
	r.Verdict, r.Seconds = string(rec.State), rec.Seconds
	r.Right = want.Verdict.allows(r.Verdict)
	r.FalseAllClear = rec.State == updatenotes.StateNothing && !r.Right
}

// score counts the model's statements of rec against what the case expects.
func (r *Result) score(rec updatenotes.Record, want Expect) {
	var kept []updatenotes.Step
	for _, s := range rec.Steps {
		if s.Origin == updatenotes.OriginNotes {
			kept = append(kept, s)
		}
	}
	r.Kept = len(kept)
	for _, s := range kept {
		r.Statements = append(r.Statements, fmt.Sprintf("[%s] %s", s.When, s.Text))
	}
	for _, d := range rec.Dropped {
		// A release that could not be read is listed by its tag; it is no statement.
		if !slices.ContainsFunc(rec.Releases, func(ref updatenotes.ReleaseRef) bool { return ref.Tag == d.Text }) {
			r.Dropped++
		}
	}
	for _, pattern := range want.Must {
		if anyMatches(kept, pattern) {
			r.Found++
		}
	}
	if want.Stop != "" && rec.Stop == want.Stop {
		r.Found++
	}
	for _, pattern := range want.MustNot {
		if anyMatches(kept, pattern) {
			r.Forbidden = append(r.Forbidden, pattern)
		}
	}
}

func anyMatches(steps []updatenotes.Step, pattern string) bool {
	re := regexp.MustCompile(pattern) // Load has compiled it
	return slices.ContainsFunc(steps, func(s updatenotes.Step) bool { return re.MatchString(s.Text) || re.MatchString(s.Quote) })
}

// draftRecord builds the record as the Builder stores it before the model reads.
func draftRecord(ctx context.Context, c Case) (updatenotes.Record, updatenotes.Facts, error) {
	facts := updatenotes.FactsOf(composeFile(c), c.Stack.Service, nil)
	dir, err := os.MkdirTemp("", "noteseval-")
	if err != nil {
		return updatenotes.Record{}, facts, err
	}
	// A left-over temporary folder harms no result.
	defer func() { _ = os.RemoveAll(dir) }()

	store := updatenotes.OpenStore(filepath.Join(dir, "update-notes.yaml"))
	builder := updatenotes.NewBuilder(caseNotes(c), store, true, time.Now)
	err = builder.Build(ctx, []updatenotes.Target{{
		Update: updatenotes.Update{
			Stack: c.ID, Service: c.Stack.Service, Image: c.Image, Running: c.From, Target: c.To, Siblings: c.Stack.OtherImages,
		},
		ConfigSource: configSource,
		Facts:        facts,
	}})
	if err != nil {
		return updatenotes.Record{}, facts, err
	}
	rec, found := store.Get(c.ID, c.Stack.Service)
	if !found {
		return updatenotes.Record{}, facts, fmt.Errorf("no record was built")
	}
	return rec, facts, nil
}

// composeFile is the invented stack of a case, holding names only.
func composeFile(c Case) *compose.File {
	service := compose.Service{Image: c.Image}
	var env []any
	for _, name := range c.Stack.EnvNames {
		env = append(env, name)
	}
	service.Environment = env
	for _, volume := range c.Stack.Volumes {
		service.Volumes = append(service.Volumes, volume)
	}
	services := map[string]compose.Service{c.Stack.Service: service}
	for i, image := range c.Stack.OtherImages {
		services[fmt.Sprintf("other-%d", i)] = compose.Service{Image: image}
	}
	return &compose.File{Services: services}
}

func notesOf(c Case) []updatenotes.Note {
	var notes []updatenotes.Note
	for _, n := range c.Notes {
		notes = append(notes, updatenotes.Note{Tag: n.Version, URL: n.URL, Text: n.Text})
	}
	return notes
}

// caseNotes is the release list of a case.
type caseNotes Case

func (c caseNotes) Releases(context.Context, relnotes.Source) ([]relnotes.Release, error) {
	var releases []relnotes.Release
	for _, n := range c.Notes {
		releases = append(releases, relnotes.Release{Tag: n.Version, URL: n.URL, Text: n.Text})
	}
	return releases, nil
}

func (c caseNotes) Page(context.Context, relnotes.Source, string) (relnotes.Release, error) {
	return relnotes.Release{}, relnotes.ErrNotFound
}

// counter times each request and keeps the model's name for the record.
type counter struct {
	chatter updatenotes.Chatter
	took    []time.Duration
}

func (c *counter) Chat(ctx context.Context, system, user string, schema json.RawMessage) (string, error) {
	started := time.Now()
	answer, err := c.chatter.Chat(ctx, system, user, schema)
	c.took = append(c.took, time.Since(started))
	return answer, err
}

func (c *counter) Model() string {
	if named, ok := c.chatter.(interface{ Model() string }); ok {
		return named.Model()
	}
	return ""
}
