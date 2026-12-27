# What's new after a release

After an update each person sees once what is new. The text ships inside the binary:
`internal/whatsnew/whatsnew.md`, read by `internal/whatsnew`, checked by its tests and written with the
skill `.claude/skills/whatsnew/SKILL.md`. Nothing is fetched from outside at run time.

## Format

```markdown
# What's new
languages: en
since: 0.47.0

## 0.48.0
### en
- **What you can do now.** One sentence. `Stacks > a stack`

## 0.47.0
nothing visible: internals only
```

- Header, three lines: the title, `languages:` (default first) and `since:` (the first version rule R4
  applies to).
- A section is `## <major.minor.patch>`, newest first. At most one is above the released version: the
  pending one.
- A section holds one `### <lang>` block per language with 1 to 5 points each, the same number in each,
  or the single line `nothing visible: <reason>`.
- A point is one line: bold title, one sentence, the place in backticks. At most 160 characters before
  the place (title, a space, the sentence; the `**` do not count). The place uses the app's labels
  joined by ` > `, or `everywhere`. No links, HTML, issue numbers or other Markdown.
- The file keeps the 20 newest sections.
- The heading is written by hand, not stamped by release-please: a stamped line would be restamped on
  the next release without news and show old text as new.

## Who writes it

- A PR that changes what a person sees or can do adds or rewrites a point in the pending section
  (`/whatsnew feature`). A `feat` PR changes the file or carries `Whats-New: none (<reason>)` in its
  body (`make check-pr`).
- The pending version is the next minor once a `feat` is in since the last release, else the next patch.
- When the check is red on the release PR, or the owner asks for a polish, the text goes to `main` as a
  `docs(whatsnew):` PR (`/whatsnew release`), and release-please rebuilds the release PR.

## The check

`make check-whatsnew`, a step of `make check`. The check is the tests of `internal/whatsnew`
(`rules_test.go`, `repo_test.go`): it uses the app's parser, and no binary is built. It reads the tree only: the file, `CHANGELOG.md` and
`.release-please-manifest.json` (the released version). Every message names the skill, and the version
when the breach belongs to one.

| Rule | Fails when |
|---|---|
| R1 | the grammar is broken, a language is missing, the point counts differ or are not 1 to 5, a point is too long, or there are more than 20 sections |
| R2 | sections are not in descending order, or more than one is above the released version |
| R3 | a section at or below the released version is not in `CHANGELOG.md` |
| R4 | the released version is at or after `since:`, its changelog section has `### Features` and the file has no section for it (or the changelog has no section for it at all) |
| R5 | against `--base`: a released section changed, was added or removed, or `since:` changed |

- A release with only fixes or dependency bumps has no Features and needs no text.
- R5 lets the oldest released sections go once 20 are in the file, lets the section R4 asks for be
  added, and lets a heading that was never released be renamed. The last two repair a red `main`. A
  base without the file has nothing frozen.
- CI runs R1 to R4 in the `test` job (`go test ./...`). The `nix build` check phase runs the package
  tests too, so a tree that breaks R1 to R4 does not build. R5 needs the base ref, which that job does not
  check out, so it runs in the local gate only.
- Known gap: a PR left open across a release, its checks not run again, can add a point to a section
  released meanwhile. That point is never shown as new, only in the full list.

## What the app does

`whatsnew.Show(file, running version, seen version)` returns the notice and the seen value to store;
`whatsnew.History(file, running version)` returns the full list. The seen value is kept per device.

| Case | Notice | Seen value to store |
|---|---|---|
| no seen value, or one that is no version (first use, and everybody at the release that brings this) | none | the running version |
| seen below running | the releases above seen, up to running, that have points: newest first, at most 3, each with at most 3 points | the running version |
| seen at or above running (same version, or a rollback) | none | unchanged |
| running is no version (`dev`, a branch build) | none | unchanged |
| the file cannot be read, a seen value below running is stored | none | unchanged, so a fixed build still shows the news |

- A running version without a section, or with `nothing visible`, adds nothing of its own. News skipped
  on the way to it is still shown: an update from 0.46.0 to a fix release 0.47.1 shows 0.47.0.
- Sections above the running version are ignored.
- With a notice, the value is stored when the person closes it or opens the full list, not when it is
  drawn. Without one it is stored at once.
- The notice never opens by itself as a window.
- The full list holds every release with all its points up to the running version, and is reached from
  the version label in More.
- A released feature reverted later keeps its section. A pending point leaves with the revert PR.

## The screen

What it looks like and its test hooks: `internal/ui/UI_SPEC.md`, "What's new".

- **The line.** One info notice in the notice bar, `skipper-cd v<running> is installed.`, with **What's
  new** and `×`. The sentence is the same after one or several versions, so its height is known before
  the first paint. A card on the Now page was rejected: it shows on one of five views, pushes the answer
  down and is a second home for notices. A window that opens by itself was rejected: it stands between
  the operator and a failed deploy.
- **Before the first paint.** The seen value lives in the browser (`localStorage`, `whatsNewSeen`), the
  rules in Go. The served page carries the running version (`data-version`) and the newest version with
  points it has (`data-whatsnew`); `app-prepaint.js` shows the line when the seen version is below the
  latter. That is the one comparison made in the browser, and
  `TestIndexHandler_TheBakedVersionDecidesAsShowDoes` holds it to `Show`.
- **The text.** `GET /api/whatsnew?seen=<version>` answers `Show` and `History` in one document. The page
  asks on load unless the seen version is the running one, and stores the answered value when there is no
  notice; else it asks when the list is opened.
- **Seen.** `×`, Escape, or a list that is on the screen. A list that failed to load is not seen: the line
  stays. Reading the full list on a rolled-back version leaves the seen value as it is.
- **The list** names each version with its points and their place, without a date: the file has none. The
  notice's list offers **Show everything** when it left out a point or an older version. A build without
  a release version says that it has no release text.
- **The way back** is the row **What's new** in More, which carries the version label. The label in the
  header is no control: the header takes no further one, and on a phone it is hidden.
- An image of a feature branch carries a released version number but is no release: it is treated like
  `dev`. Another host's version never brings a notice.
- **Escape** closes the line last: an open pop-out or list of app addresses, a page or a fullscreen log over
  it, a field being typed in, and a detail or embedded log that the key closes come first. A list filter that Escape clears goes with the same press.
- **Voiced once.** The line is `aria-live="off"` inside the notice bar, because the bar would speak it
  again when it returns after another notice; the announcer says it once, when the line first shows.
