# ADR-0081: Release notes are read by rule and, optionally, by a local model that only extracts

Status: proposed
Date: 2026-12-22

## Context

The update check (ADR-0054) says that an update exists and how big the step is. It does not say what the update
asks of the operator. In real use a list of "some major updates" was handed to an assistant, because nothing said
which of them needs a dump, a renamed setting or a stop at an intermediate version. The facts are in the release
notes, which are long, differ per project and are text by strangers.

## Decision

skipper reports what an update needs, as a record per update, from two sources:

1. **Rules in code** for a small list of known images (database majors, apps that allow one major at a time), the
   list of releases between the running and the new version, and a plain search of their notes for upgrade words
   and for names the stack itself uses.
2. **Optionally a language model** behind an Ollama-compatible address in the operator's network. It reads one
   release note at a time and returns statements of four fixed kinds, each with a passage copied from the note.

Code decides everything that matters: a statement is kept only when its passage is found in the note; the verdict
(nothing to do, to do, unclear) is computed from what was kept, dropped and read; "touches this stack" is a string
match; a required version is compared with the running one. The model gets no tool, no secret and no value, only
names. Its answer is stored, shown as text and offered as text to copy. Nothing is triggered by it. Without a
configured address the model part does not exist.

Reading happens ahead for the updates where it pays (major steps, rule hits, flagged notes) and on request otherwise, one request at a time, with limits on size and
time, and can be stopped. A reading that cannot finish is "unclear" or "reader offline", never "nothing to do".

Ticks on steps are stored in a state file of their own. They gate nothing.

## Consequences

- The Updates view says per update whether it needs something, and a database major carries its steps without any
  model.
- skipper gains outbound requests to the forges of images that have an update, and, when configured, to one model
  address. Both can be switched off; the update check package is unchanged.
- A list from the model can miss a step. Every result says so and links every note. The evaluation set in the
  repository is the gate for recommending the model part.
- One more state file and four routes, three of them writing (start a reading, stop it, tick a step). None
  touches a deploy.

## Alternatives considered

- **Let the model decide the verdict and what applies.** Measured on five public cases: 2 of 5 verdicts right,
  against 5 of 5 when code decides. Rejected.
- **A cloud model.** Better reading, but stack facts would leave the network and the feature would cost money per
  use. Rejected as a default; the address is the operator's choice.
- **An agent with tools that follows links and reads guides.** More complete, and the attack surface of text by
  strangers steering a tool user. Rejected.
- **Rules only.** Safe and cheap, kept as stage one. It cannot know a renamed setting of an arbitrary app.
- **Leave it to Renovate's pull-request text.** Right where Renovate runs; it shows the notes, it does not say
  what in them concerns this stack, and not every host runs it.
