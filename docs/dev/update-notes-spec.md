# Update notes

skipper reports what an available update asks of the operator
([ADR-0081](adr/0081-release-notes-read-by-rule-and-model.md)). Built so far:
the rules for known images and the search of a release note without a model
(`internal/updatenotes`), and the client that talks to a language model
(`internal/llm`); nothing calls any of them yet.

## The record

An update is one service of one stack: `Stack`, `Service`, `Image` (repository
without tag or digest), `Running` and `Target` (tags) and `Siblings` (image
references of the stack's other services).

The rules answer with an `Advice`: `Level`, `Rule`, `Line`, `Stop` and `Steps`.
`Level` is the step between the two tags (`patch`, `minor`, `major`,
`unclassifiable`), and `digest` when they are the same tag. An empty `Rule`
means no rule fired; then only `Level` is set.

A step is one thing to do or check:

| JSON field | Content |
|---|---|
| `id` | `StepID` of the origin and a key |
| `when` | `first`, `before`, `change` or `after` |
| `text` | what to do |
| `why` | the reason; rule steps only, omitted when empty |
| `origin` | `rule` or `notes` |
| `quote` | the passage of the note; notes steps only |
| `version`, `url`, `touches` | omitted when empty |
| `backup` | the step asks for a backup or a dump; omitted when false |

`StepID` is the first 12 hex characters of SHA-256 over `origin + "\n" + key`.
The key of a rule step is `<rule>/<position>`, counted from 1 over all steps of
the rule, so leaving out the first one does not move the IDs of the others.

## Rules for known images

Image names are compared without tag, digest, registry host and `library/`.

A version is read from the start of a tag, after an optional `v` or `version-`;
a first number of 1000 or more is a date or build number, not a version. A
rule that cannot read a version it needs does not fire.

The PostgreSQL major is read from the `pg<N>` part when the tag has one
(`pg16-v0.2.0` and `2.17.2-pg16` → 16), else from the start of the tag (`16.6`
→ 16, `14-vectorchord0.3.0-pgvectors0.2.0` → 14). Before PostgreSQL 10 the
major is the first two numbers (`9.5.25` and `pg9.5` → 9.5), so 9.5 → 9.6 is a
`database major`; a lone `9` against a `9.x` names no major, and no rule fires.

"The tag grows" means both tags have the same shape and the target is newer
(`imageref.NewerTag`).

| Family | Images | Fires when | Rule |
|---|---|---|---|
| PostgreSQL | `postgres`, `postgis/postgis`, `pgvector/pgvector`, `timescale/timescaledb`, `tensorchord/pgvecto-rs`, `ghcr.io/immich-app/postgres` | the PostgreSQL major grows | `database major` |
| PostgreSQL | same | the major is equal, the tag has no `pg<N>` part and grows | `database patch` |
| MariaDB | `mariadb`, `linuxserver/mariadb` | the first two numbers grow | `database series` |
| MariaDB | same | they are equal and the tag grows | `database patch` |
| MongoDB | `mongo` | the running version is 4.4 or newer and the first number grows by more than one | `one major at a time` |
| Nextcloud | `nextcloud`, `linuxserver/nextcloud` | the first number grows by more than one | `one major at a time` |

A tag with a `pg<N>` part versions an extension in front of it, and an extension
release can need work of its own, so it never gets `database patch`. MongoDB
before 4.4 has further 4.x series in between, which the rule does not know.

For every image, checked before the table: the same tag twice is `rebuilt`, and
a target older than the running version of the same shape is `downgrade`.

In the texts, `<old>` and `<new>` are majors (`16`, `9.6`), `<running>` and `<target>` tags,
`<service>` the service name and `<stop>` the version to install first.

| Rule | Line | Stop |
|---|---|---|
| `downgrade` | This is a downgrade: `<target>` is older than `<running>`. Most software cannot open data written by a newer version. | |
| `rebuilt` | Same version, new image. A rebuild has no release notes. | |
| `database major` | A database major: the data of `<old>` does not start under `<new>`. It needs a dump and a restore. | |
| `database patch` | A database patch keeps the data format. By skipper's rules nothing is needed. | |
| `database series` | A new MariaDB series upgrades the data in place and cannot go back. | |
| `one major at a time` (MongoDB) | MongoDB upgrades one major at a time: 6 → 7 → 8. | `<running major + 1>.0` |
| `one major at a time` (Nextcloud) | Nextcloud upgrades one major at a time: 28 → 29 → 30. | `<running major + 1>` |

The chain in the last two lines runs from the running to the target major.

| Rule | # | When | Text | Why |
|---|---|---|---|---|
| `database major` | 1 | before | Check that `<sibling repositories, comma separated>` supports PostgreSQL `<new>`. (only with siblings) | The other services of this stack use this database. |
| | 2 | before, backup | Dump the database while `<running>` still runs, and keep the file outside the data volume. | A copy of the data folder is not enough: `<new>` cannot read it. |
| | 3 | change | In Git: set the tag of `<service>` to `<target>` and give it a new, empty data volume. | `<target>` refuses to start on a data folder written by `<old>`. |
| | 4 | after | Restore the dump into `<target>`, then let the other services start. | |
| `database series` | 1 | before, backup | Take a backup or a dump while `<running>` still runs. | After the first start of `<target>` the data cannot be used by `<running>` any more. |
| | 2 | change | In Git: set the tag of `<service>` to `<target>` and set MARIADB_AUTO_UPGRADE=1 on it, or run mariadb-upgrade in the container after the start. | |
| | 3 | after | Check the container log for the end of the upgrade before you rely on the service. | |
| `one major at a time` (MongoDB) | 1 | first | Go to the newest `<stop>` release first and let it start once. | |
| | 2 | before | Before each step, set the feature compatibility version to the version that runs. | |
| `one major at a time` (Nextcloud) | 1 | first | Go to the newest `<stop>` release first and let its upgrade finish. | |

The publisher pages the rules rest on:

- PostgreSQL family: <https://www.postgresql.org/docs/current/upgrading.html>
- MariaDB: <https://mariadb.com/kb/en/downgrading-between-major-versions-of-mariadb/>,
  <https://hub.docker.com/_/mariadb>,
  <https://docs.linuxserver.io/images/docker-mariadb/>
- MongoDB: <https://www.mongodb.com/docs/manual/release-notes/8.0-upgrade-standalone/>
- Nextcloud: <https://docs.nextcloud.com/server/latest/admin_manual/maintenance/upgrade.html>

## Without a model

Two things are read from a release note by text search alone: the upgrade words
it contains and the names of this stack it mentions.

### Upgrade words

Matched without regard to case, reported by these names in this order:

| Name | Pattern |
|---|---|
| `breaking` | `\bbreaking\b` |
| `migration` | `\bmigrat(e\|ion\|ing)\b` |
| `backup` | `\bback ?up\b\|\bdump\b` |
| `removed` | `\bremoved?\b\|\bno longer\b\|\bdrop(s\|ped)? support\b` |
| `renamed` | `\brenamed?\b` |
| `deprecated` | `\bdeprecat` |
| `manual` | `\bmanual(ly)?\b` |
| `required version` | `only supported from\|\b(upgrade\|update) to .{0,40}\bfirst\b` |
| `before updating` | `\bbefore (you )?(upgrad\|updat)` |
| `after updating` | `\bafter (you )?(upgrad\|updat)` |

### Names of the stack

The names are taken for one service of a stack and never hold a value:

- Environment names: the keys of the service's `environment` (map or list) and
  of its env files that match `^[A-Za-z_][A-Za-z0-9_]{0,63}$`.
- Volume paths: the container paths of the service's `volumes` that start with
  `/`, have at most 128 characters and no space.
- Images: the repositories of the stack's other services, without tag and
  digest. A note is searched for the last part of the repository
  (`ghcr.io/immich-app/postgres` → `postgres`). An interpolated registry is left
  out; a repository that stays interpolated is skipped.

A name counts when it occurs, in the same case, as a whole token: no letter,
digit or underscore directly before or after. Environment names shorter than 4
characters and volume paths shorter than 5 are not searched. Found names are
listed once: environment names, then volume paths, then images, each sorted.

### Parts of a long note

A note is cut before lines that start with one to four `#` and a space.
Neighbouring sections are joined while the part stays within the limit, counted
in characters. A longer section is cut after the last line break that fits, or
at the limit when there is none in its second half. The parts joined give the
note. A limit below 1 does not cut.

## Sources

Added by a later change.

## Reading with a model

One chat request to an Ollama-compatible server: `POST <base>/api/chat` with
`Content-Type: application/json`. A trailing `/` on the base address is ignored.

```json
{
  "model": "<model>",
  "messages": [{ "role": "…", "content": "…" }],
  "format": { "…": "the JSON schema of the answer" },
  "stream": false,
  "think": false,
  "options": { "temperature": 0 }
}
```

Without a schema, `format` is left out. No other field is ever sent: the model
server is shared, and `keep_alive` or a model-loading option such as `num_ctx`
would unload or reload the model for everyone. Tools are never sent.

The answer is read up to 64 KB. Used fields: `message.content`,
`prompt_eval_count`, `eval_count`.

The client sets no time limit and does not retry; the caller's context sets the
limit. It never logs the messages.

It fails with one of five errors a caller can tell apart:

| Error | When |
|---|---|
| `ErrOffline` | sending the request or reading the answer failed; wraps the cause |
| `ErrNoModel` | status 404 |
| `ErrTimeout` | the context's deadline passed |
| `ErrTooLarge` | the answer is larger than 64 KB |
| `ErrBadAnswer` | a status 200 body that does not decode or has an empty `message.content` |

A cancelled context returns the context's own error. Any other status that is
not 200 returns `llm: server answered <status>`.

## API

Added by a later change.

## UI

Added by a later change.
