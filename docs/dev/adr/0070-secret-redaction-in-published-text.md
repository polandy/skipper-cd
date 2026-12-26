# ADR-0070: Secrets are masked out of events and the UI log

Date: 2026-11-19

## Status

Accepted. Extends [ADR-0063](0063-failure-event-names-the-cause.md).

## Context

ADR-0063 put a failed command's stderr into the deploy error. That text reaches
the event stream, the history, the audit log and notifications, and the slog
line next to it, like every child process's output, is teed into the in-memory
log served at `/api/logs`. Neither surface needs authentication. A hook that
echoes `$DB_PASSWORD`, a compose error quoting an interpolated value, or git
printing a credentialed remote URL therefore published the secret. Diffs are a
third way out: a compose file or a watched file can hold a secret inline that no
env file ever names.

## Decision

`internal/redact.Secrets` is one process-wide set of secret values plus a rule
for URL credentials. It is applied where text leaves skipper:

- `Deployer.emit` masks the event's error and diffs, which covers history,
  audit, notifications and the UI events alike.
- `logbuf.Log` masks every entry's message and attr values, slog records and
  child-process lines alike, before it is stored or streamed.

An env file that does not parse has no pair to match: compose quotes the
faulty line, whatever it holds. `internal/redact` keeps the file and line
number of compose's `failed to read <path>:` message, matched only at the start
of a line, and replaces the rest with a fixed text per known form. In `docker`
output an unknown form quotes nothing either; other programs (a hook running
compose) are rewritten for the known forms only, so their own read errors stay.
It runs
where command output is taken in: the line writer behind the log ring and the
stderr tail, the deploy failure cause, and the stderr of a container-log read.
Lines following the message on the same stream are withheld, since a multi-line
value continues it. skipper's own env-file parser names the line number only.
Compose names no line for a template error, so the file name stands alone; no
second parser guesses one. The console keeps compose's raw output, as below.

The set is filled where env is resolved for a compose call, hook or log read
(`Deployer.resolveEnv`): the vars file, the stack's env files and the process
environment. A value is registered only when one of its key's
`_`-separated words names a secret (contains `PASS`, `SECRET`, `TOKEN`, `CRED`,
`PRIVATE`, `SALT`, `DSN`, or ends in `KEY` or `AUTH`, any case) and the value is
at least 6 characters long and not a number or switch (`true`, `enabled`, …).
Every registered value is masked in *all* published text, so a plain value
under a lookalike key (`KEYCLOAK_URL`, `GIT_AUTHOR_NAME`, `SMTP_AUTH=true`) would
blank out unrelated words everywhere; the word rule and the value filter exist
for that. Values are never removed, so a rotated
secret stays masked for the life of the process. URL userinfo in any text is
masked the way `git.RedactURL` masks `repo_url`: a password always, a lone
username (an access token) except on `ssh://`.

Diffs are also masked by position (`maskDiff`), before they are stored or
logged, console included. An env file (`env_files`, the `vars_file`, the
`env_file` of an `include:` entry in the compose file, its override or a file
they include) gets the strict form: its diff keeps keys only; its values are
verbatim, so one that looks like a YAML block header is masked like any other.
So is the diff of every file that is no input anymore, unless it has an
override's name: state does not say whether it was an env file (ADR-0002). A file deleted from a
watched directory is no exception, since the same push may have dropped it from
`env_files`; the price is that the diff of a deleted plain file hides its values
too. In any other file the value of a key that names a secret by the rule above
is replaced, in
`KEY=value`, `KEY: value` and JSON form; a value spanning lines or starting
below its key (an open quote, a value in triple quotes, a YAML block scalar, a
plain scalar or a list) is
replaced line by line, and so is a service's list of `secrets:` names. Switches
and plain variable references stay readable.
A hunk may start inside such a value, so the old and the new file are replayed up
to the hunk; when a file cannot be read, the whole hunk is masked. Git's three
context lines alone cannot tell, and asking git for the whole file as context
would change the diff every other consumer reads. The value filter does not apply here: only that one
position is hidden, so a short or numeric password is masked too.

## Consequences

- The console (journal) keeps the full text of errors and command output; diffs
  are masked there too. It is the operator's own surface,
  readable only by those who can read the env files anyway, and the one place
  left to debug a masked line.
- A secret under a key the rule misses is not masked, unless it is a URL
  password, which the URL rule catches. The same holds in a diff for a secret
  inside a command line, a flow mapping (`{KEY: value}`) or a raw key file.
- A secret is masked only after the first run read it, so output from before
  that (startup, the first sync) is covered by the URL rule alone.
- `/api/container-logs` streams the containers' own output and is not masked;
  restricting who can read it is an access question (authentication), not this
  one.
- The clone's `.git/config` still holds a credentialed `repo_url`. It lives in
  skipper's private state directory; the leak this ADR closes is the output path.

## Alternatives considered

- **Mask every env-file value**, as the diff does. Rejected: env files also
  carry ports, image tags and hostnames, and masking `1.2.3` or `postgres`
  wherever it appears would mangle exactly the error lines ADR-0063 added.
- **Redact in `withFailureCause` only.** Rejected: the same text reaches the log
  through the slog line and the child-output tee, and a hook's stdout never
  passes through the failure cause.
- **A git credential helper instead of a token in the URL.** Not needed for this
  leak: the URL rule masks the token wherever git prints it.
