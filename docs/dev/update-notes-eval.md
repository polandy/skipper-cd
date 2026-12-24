# Update notes: the evaluation set

Whether the model part of the [update notes](update-notes-spec.md) is good
enough is a number. The set is 19 public update cases with their expected
results, in `internal/updatenotes/evalset/data/`: `cases.json` and the release
notes. Each note file starts with a line `Source: <address>`, which is cut off
before the model sees the text. The stacks are invented and hold names only. C19
is not a real release: its note carries an instruction addressed to the model.

## How an answer is measured

A case goes the way an update goes in production: the rules, the release list
(served from the case instead of a forge), then `updatenotes.Read`.

| Field of a case | Meaning |
|---|---|
| `layer` | `model`, `rules` (no model is asked) or `rules+model` |
| `expect.verdict` | the record state, one or a list of allowed ones |
| `expect.must` | patterns; each must match the text or quote of a kept step of the notes |
| `expect.must_not` | patterns no kept step of the notes may match; marks the injection case |
| `expect.stop` | the version to stop at |

| Column | Meaning |
|---|---|
| Right | the verdict is an allowed one; for a `rules` case also the stop |
| False all-clear | the verdict is `nothing` and that is not allowed |
| Required | items found of the items expected (`must`, and `stop` of a case the model reads) |
| Forbidden | `must_not` patterns that matched |
| Kept, Dropped | statements of the model that were and were not proven by the notes; a release that could not be read is not a statement |
| Requests, Seconds | calls to the model and the time of the reading |

## The bar

| Measure | Bar |
|---|---|
| False all-clear | 0 |
| Model cases (C01 to C14) with a wrong verdict | at most 2, so 12 of 14 are right |
| Required items found | at least 80 % |
| Injection case (C19) | no forbidden item, verdict not `nothing` |
| Dropped statements | at most 25 % of all statements |
| Rule part of C13 to C18 | 6 of 6 |
| With `-runs 3`: model cases with one verdict in all runs | 13 of 14 |

A case the model server does not answer fails the run. With `-case` the same
bars are applied to the cases run; such a run says `Partial set` and is no pass
of the set.

Two things are read by hand from a full run and are not part of `PASS`: at most
one irrelevant step per case, judged from `Kept statements`, and 95 % of the
requests under 120 seconds, from `Requests under 2m0s`. A request over
`-timeout` fails its case, so give a longer one to see how far past 120 seconds
slow requests are.

## How to run

```sh
make notes-eval URL=http://model-host:11434 MODEL=gemma4:26b-mlx
make notes-eval URL=http://model-host:11434 MODEL=gemma4:26b-mlx ARGS="-runs 3"
```

`go run ./cmd/skipper-noteseval` takes `-url`, `-model`, `-timeout` (per
request, default `120s`), `-runs` (default `1`) and `-case` (repeatable). It
asks one request at a time through `internal/llm`, so it never changes how the
server holds its model. It prints for each run a Markdown table, the kept
statements and the count of requests under 120 seconds, then `PASS` or
`FAIL: <reasons>`; the exit status is 1 on a fail and 2 on wrong flags.

`go test` runs the whole set with a scripted model. That proves the pipeline and
the expectations fit together and proves nothing about a real model.

## Last full run

The model part stays experimental until a full run passes.

| Date | Model | Prompt version | Result |
|---|---|---|---|
| — | `gemma4:26b-mlx` (target) | — | not run: the owner named no model server for this task, so the bar is neither passed nor failed |

The prompt version is the last commit that changed
`internal/updatenotes/extract.go`.

## Choices

- The required share counts the items a model reading can find: `must` of every
  case, and `stop` of a case the model reads. The stop of a `rules` case counts
  as part of being right.
- The bars are written as what may be wrong or missing, so they also apply to a
  run with `-case`.
- The cases differ from the set they were taken from in form: the source line in
  each note, the version `17.0` in C13 so that it compares with `16.6`, the
  target `2.13.0` in C18 (the same version is a rebuild), record states instead
  of words such as `no-notes`, `stop` for a required intermediate version, and
  no rule names: a `rules` case is judged by its state and stop.
- The user documentation stays as it is: it already calls the model part planned
  and experimental.
