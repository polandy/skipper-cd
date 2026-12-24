// Command skipper-noteseval runs the update-notes evaluation set against a real model (docs/dev/update-notes-eval.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/polandy/skipper-cd/internal/llm"
	"github.com/polandy/skipper-cd/internal/updatenotes/evalset"
)

const (
	defaultTimeout = 120 * time.Second
	maxUnstable    = 1 // 13 of 14 model cases keep their verdict
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	status := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}

type options struct {
	url, model string
	timeout    time.Duration
	runs       int
	cases      []string
}

// run returns the exit status: 0 passed, 1 failed, 2 wrong usage.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	var cases []evalset.Case
	if err == nil {
		cases, err = evalset.Load()
	}
	total := len(cases)
	if err == nil {
		cases, err = picked(cases, opts.cases)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "skipper-noteseval:", err)
		return 2
	}
	out := &printer{w: stdout}
	passed := evaluate(ctx, opts, cases, total, out)
	if out.err != nil {
		_, _ = fmt.Fprintln(stderr, "skipper-noteseval: write the result:", out.err)
		return 1
	}
	if !passed {
		return 1
	}
	return 0
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet("skipper-noteseval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opts.url, "url", "", "base URL of the Ollama-compatible server, e.g. http://model-host:11434 (required)")
	fs.StringVar(&opts.model, "model", "", "model to ask (required)")
	fs.DurationVar(&opts.timeout, "timeout", defaultTimeout, "time limit of one request")
	fs.IntVar(&opts.runs, "runs", 1, "how often to run the set; above 1 the verdicts must stay the same")
	fs.Func("case", "run only this case, e.g. C05 (repeatable)", func(id string) error {
		opts.cases = append(opts.cases, id)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	switch {
	case fs.NArg() > 0:
		return opts, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	case opts.url == "":
		return opts, errors.New("-url is required")
	case opts.model == "":
		return opts, errors.New("-model is required")
	case opts.runs < 1:
		return opts, errors.New("-runs must be at least 1")
	case opts.timeout <= 0:
		return opts, errors.New("-timeout must be positive")
	}
	return opts, nil
}

// picked is the set in its own order, or only the cases named.
func picked(cases []evalset.Case, ids []string) ([]evalset.Case, error) {
	if len(ids) == 0 {
		return cases, nil
	}
	for _, id := range ids {
		if !slices.ContainsFunc(cases, func(c evalset.Case) bool { return c.ID == id }) {
			return nil, fmt.Errorf("-case %q: no such case", id)
		}
	}
	return slices.DeleteFunc(cases, func(c evalset.Case) bool { return !slices.Contains(ids, c.ID) }), nil
}

// evaluate runs the set, prints what came out and reports whether every bar was met.
func evaluate(ctx context.Context, opts options, cases []evalset.Case, total int, out *printer) bool {
	chatter := chatter{client: llm.New(opts.url, opts.model, &http.Client{}), timeout: opts.timeout}
	var runs []evalset.Report
	var failed []string
	out.printf("Model %s\n", opts.model)
	for i := 1; i <= opts.runs; i++ {
		report := evalset.Run(ctx, chatter, cases)
		runs = append(runs, report)
		if opts.runs > 1 {
			out.printf("\nRun %d of %d\n", i, opts.runs)
		}
		out.table(report)
		out.readByHand(report)
		_, reasons := report.Pass()
		for _, reason := range reasons {
			if opts.runs > 1 {
				reason = fmt.Sprintf("run %d: %s", i, reason)
			}
			failed = append(failed, reason)
		}
	}
	if len(cases) < total {
		out.printf("\nPartial set: %d of %d cases.\n", len(cases), total)
	}
	if opts.runs > 1 {
		same, of := evalset.Stable(runs)
		out.printf("\nSame verdict in all %d runs: %d of %d model cases.\n", opts.runs, same, of)
		if of-same > maxUnstable {
			failed = append(failed, fmt.Sprintf("%d model cases changed their verdict between runs, at most %d may", of-same, maxUnstable))
		}
	}
	if len(failed) > 0 {
		out.printf("\nFAIL: %s\n", strings.Join(failed, "; "))
		return false
	}
	out.printf("\nPASS\n")
	return true
}

// underLimit counts the requests of a run that took less than limit.
func underLimit(report evalset.Report, limit time.Duration) (under, of int) {
	for _, r := range report.Results {
		for _, took := range r.Took {
			of++
			if took < limit {
				under++
			}
		}
	}
	return under, of
}

// printer keeps the first failed write.
type printer struct {
	w   io.Writer
	err error
}

func (p *printer) printf(format string, args ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.w, format, args...)
	}
}

// table prints one Markdown row per case.
func (p *printer) table(report evalset.Report) {
	p.printf("\n| Case | Verdict | Right | False all-clear | Required | Forbidden | Kept | Dropped | Requests | Seconds |\n")
	p.printf("|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range report.Results {
		verdict := r.Verdict
		if r.Err != nil {
			verdict = "error"
		}
		p.printf("| %s | %s | %s | %s | %d/%d | %s | %d | %d | %d | %.1f |\n", r.ID, verdict, yesNo(r.Right), yesNo(r.FalseAllClear),
			r.Found, r.Required, strings.Join(r.Forbidden, ", "), r.Kept, r.Dropped, r.Requests, r.Seconds)
	}
}

// readByHand prints what the bar leaves to the reader.
func (p *printer) readByHand(report evalset.Report) {
	p.printf("\nKept statements:\n")
	for _, r := range report.Results {
		for _, statement := range r.Statements {
			p.printf("- %s %q\n", r.ID, statement) // quoted: it is model output
		}
	}
	under, of := underLimit(report, defaultTimeout)
	p.printf("\nRequests under %v: %d of %d.\n", defaultTimeout, under, of)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// chatter gives the model seam of updatenotes a client and a time limit per request.
type chatter struct {
	client  *llm.Client
	timeout time.Duration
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

// Model names the model for the record.
func (c chatter) Model() string { return c.client.Model() }
