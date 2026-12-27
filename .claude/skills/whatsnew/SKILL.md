---
name: whatsnew
description: Write the release text people see in the app after an update (internal/whatsnew/whatsnew.md). Use in a PR that changes what a person sees or can do ("/whatsnew feature"), and when the release PR's whatsnew check is red or the owner asks for the text of a release ("/whatsnew release").
argument-hint: feature | release
---

# What's new

skipper-cd shows each person once, after an update, what is new in that release. The text is
`internal/whatsnew/whatsnew.md` (embedded into the binary). You write it for the operators who run
and watch skipper, in English. Format and rules: `docs/dev/whatsnew-spec.md`. The check is
`make check-whatsnew` (a step of `make check`; CI runs it inside `go test ./...`).

## Facts you read first

1. The released version: `.release-please-manifest.json`.
2. The pending version: the released version plus one step. Minor once a `feat` is in since the last
   release (`git log v<released>..origin/main --format=%s`, or your own change is a `feat`), else patch.
3. The pending section: the `## <pending version>` section of `whatsnew.md`, if there is one.
4. The app's own words: `internal/ui/UI_SPEC.md` and `internal/ui/static/`. Every view, tab and button
   you name is named exactly as there.

## Mode: feature

You are in a branch with a change. Decide first whether a person notices it.

- Yes: they can do something they could not do before, something moved, or something they do often
  became shorter. Write or rewrite a point.
- No: internals, tests, CI, refactors, performance nobody feels, a fix for something that never reached
  a release, server upkeep. Write nothing. In a `feat` PR, say it in the description:
  `Whats-New: none (<reason>)` (`make check-pr` wants one of the two).
- A fix: only when people met the fault and will meet the difference. Most fixes get no point.

Then:

1. If there is no pending section, add one on top, with a `### en` block. A `feat` PR that finds a
   patch heading renames it to the next minor.
2. Read the points that are already there. Your change may belong into one of them: a second step of
   the same feature extends the existing point, it does not get its own.
3. Write your point (rules below).
4. More than 5 points: fold the two closest together and keep what a person can do in each. Never drop
   another PR's point to make room; fold it.
5. Never change a section at or below the released version. A mistake there is corrected by a point in
   the pending section, and only if people would otherwise be misled.
6. Run `make check-whatsnew`. Green before you push.

## Mode: release

The release PR is open and its whatsnew check is red, or the owner asked for the text.

1. Read the release PR: `gh pr list --label "autorelease: pending" --json number,title`, then its
   changelog section (`gh pr diff <number>`, the part for `CHANGELOG.md`). The title names the version
   that will be released.
2. Work in a fresh branch from `origin/main`, never on the release branch (it is rebuilt after every
   merge and your commit would be lost).
3. Make the pending section's heading the version from the release PR title.
4. Go through the changelog section entry by entry and sort each into: already covered by a point,
   needs a point, nothing a person notices. Read the merged PR (`gh pr view <number>`) when the entry
   alone does not tell you what a person sees. Releases are bundled weekly: expect 10 to 20 entries
   and fold hard.
5. Write the section as a whole: at most 5 points, the one most people will meet first. Group by what
   a person does, not by the scopes of the commits.
6. Nothing a person notices in the whole release: the section is the one line
   `nothing visible: <reason>`. The app then shows nothing for this version.
7. Delete sections from the bottom until 20 are left.
8. `make check-whatsnew`, then `make check`. Open a PR titled
   `docs(whatsnew): the release text of <version>`. Its description lists, per changelog entry, where
   it went (point N, or "not visible: reason"), so the reviewer can check your sorting.
9. Report the PR. Merging it rebuilds the release PR; you do not touch the release PR.

## How a point is written

One line, the place in backticks at its end:

    - **<what you can do now>.** <one sentence>. `<where>`

- The bold part is a thing a person can do or see, in their words, at most 6 words. Not the name of a
  component, not a verb in the past ("added", "improved", "fixed").
- The sentence says how, or what changed for them. One sentence, at most 160 characters with the bold
  part. Address the reader as the app does. A config key may be named, in plain text.
- The place is the way there in the app's labels, joined by ` > `: `Stacks > a stack`. A thing without
  a single place: `everywhere`.
- No version numbers, issue numbers, links, other Markdown, names of files, libraries or people, no "we".
- No promise about what comes later. No apology for what was broken.
- Read each point as someone who has never seen the PR: would they know what to open? If not, rewrite.

## What you never do

- Never write a text for a version that is already released, except the section the check asks for
  on a red `main` (R4).
- Never fetch text from anywhere at run time, and never put a URL into the file.
- Never weaken the check to get a text through; shorten the text.
