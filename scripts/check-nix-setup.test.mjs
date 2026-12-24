// Tests for check-nix-setup.mjs, wait-nix-cache.sh and the setup-nix action.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..");
const SHA = "a".repeat(40);
const SETUP = "      - uses: ./.github/actions/setup-nix\n";

function repo(t, files) {
  const dir = mkdtempSync(join(tmpdir(), "nix-setup-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  for (const [name, content] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, name)), { recursive: true });
    writeFileSync(join(dir, name), content);
  }
  return dir;
}

const workflow = (steps) => `name: x\non:\n  push:\njobs:\n  nix-job:\n    runs-on: ubuntu-latest\n    steps:\n${steps}`;

function check(t, steps) {
  const dir = repo(t, { ".github/workflows/x.yml": workflow(steps) });
  const r = spawnSync("node", [join(here, "check-nix-setup.mjs"), dir], { encoding: "utf8" });
  return { status: r.status, out: r.stdout + r.stderr };
}

test("a job that runs Nix behind the shared step passes", (t) => {
  const r = check(t, `${SETUP}      - run: nix flake check -L\n`);
  assert.equal(r.status, 0, r.out);
  assert.match(r.out, /OK: 1 job\(s\)/);
});

for (const [name, steps, want] of [
  ["runs nix without the shared step", "      - run: nix flake check -L\n", /x\.yml:8: job nix-job runs Nix before/],
  ["runs nix in a block script without it", "      - run: |\n          echo hi\n          nix build .#default\n", /x\.yml:10: job nix-job runs Nix before/],
  ["runs a Nix action without it", `      - uses: DeterminateSystems/update-flake-lock@${SHA} # v1.0.0\n`, /x\.yml:8: job nix-job runs Nix before/],
  ["runs nix ahead of the shared step", `      - run: nix build\n${SETUP}`, /x\.yml:8: job nix-job runs Nix before/],
  ["installs Nix on its own", `${SETUP}      - uses: DeterminateSystems/nix-installer-action@${SHA} # v1.0.0\n`, /x\.yml:9: job nix-job installs Nix itself/],
  ["fetches tools and may build them", `${SETUP}      - run: nix shell nixpkgs#actionlint -c actionlint\n`, /x\.yml:9: job nix-job fetches tools without --max-jobs 0/],
]) {
  test(`a job that ${name} fails`, (t) => {
    const r = check(t, steps);
    assert.equal(r.status, 1, r.out);
    assert.match(r.out, want);
  });
}

const GOOD = `${SETUP}      - run: nix build\n`;
const BAD_STEPS = "    steps:\n      - run: nix build\n";

for (const [name, steps, want] of [
  ["after a comment in column 0", `${GOOD}# why\n  bad:\n${BAD_STEPS}`, /job bad runs Nix before/],
  ["whose key carries a comment", `${GOOD}  bad: # why\n${BAD_STEPS}`, /job bad runs Nix before/],
  ["that puts an option ahead of nix shell", `${SETUP}      - run: nix --accept-flake-config shell nixpkgs#hello\n`, /fetches tools without --max-jobs 0/],
  ["that fetches tools with nix-shell", `${SETUP}      - run: nix-shell -p hello --run hello\n`, /fetches tools without --max-jobs 0/],
]) {
  test(`a job ${name} is checked`, (t) => {
    const r = check(t, steps);
    assert.equal(r.status, 1, r.out);
    assert.match(r.out, want);
  });
}

test("jobs indented by four spaces are checked", (t) => {
  const dir = repo(t, {
    ".github/workflows/a.yml": workflow(GOOD),
    ".github/workflows/b.yml": "jobs:\n    bad:\n        steps:\n            - run: nix build\n",
  });
  const r = spawnSync("node", [join(here, "check-nix-setup.mjs"), dir], { encoding: "utf8" });
  assert.equal(r.status, 1, r.stdout);
  assert.match(r.stdout, /b\.yml:4: job bad runs Nix before/);
});

test("the word run behind another subcommand is not a tool fetch", (t) => {
  const r = check(t, `${SETUP}      - run: nix develop -c make run\n`);
  assert.equal(r.status, 0, r.out);
});

test("tools fetched with --max-jobs 0 pass", (t) => {
  const r = check(t, `${SETUP}      - run: nix shell --max-jobs 0 nixpkgs#actionlint -c actionlint\n`);
  assert.equal(r.status, 0, r.out);
});

test("comments, step names and the cache host are not Nix commands", (t) => {
  const steps = `      - name: nix is only mentioned\n        run: echo cache.nixos.org # nix build\n      # nix build\n${SETUP}      - run: nix build\n`;
  const r = check(t, steps);
  assert.equal(r.status, 0, r.out);
});

test("finding no job that runs Nix fails instead of passing", (t) => {
  const r = check(t, "      - run: make test\n");
  assert.equal(r.status, 1, r.out);
  assert.match(r.out, /no job runs Nix/);
});

test("this repository's workflows pass", () => {
  const r = spawnSync("node", [join(here, "check-nix-setup.mjs"), root], { encoding: "utf8" });
  assert.equal(r.status, 0, r.stdout + r.stderr);
  assert.match(r.stdout, /OK: 3 job\(s\)/);
});

test("the shared action waits for the cache before it installs Nix, and sets the fetch settings", () => {
  const action = readFileSync(join(root, ".github/actions/setup-nix/action.yml"), "utf8");
  const wait = action.indexOf("scripts/wait-nix-cache.sh");
  const install = action.indexOf("DeterminateSystems/nix-installer-action@");
  assert.ok(wait > 0 && install > wait, "wait step must come before the installer");
  assert.match(action, /extra-conf: \|\n\s+connect-timeout = 30\n\s+download-attempts = 5\n/);
  assert.doesNotMatch(action, /continue-on-error|max-jobs|fallback/);
});

// curl answers from the given failure count on; sleep only records its argument.
function wait(t, failures) {
  const dir = repo(t, {
    curl: '#!/bin/sh\necho "$@" >>"$LOG/curl.log"\n[ "$(wc -l <"$LOG/curl.log")" -gt "$FAILURES" ] || exit 28\n',
    sleep: '#!/bin/sh\necho "$@" >>"$LOG/sleep.log"\n',
  });
  for (const f of ["curl", "sleep"]) chmodSync(join(dir, f), 0o755);
  const r = spawnSync("sh", [join(here, "wait-nix-cache.sh")], {
    encoding: "utf8",
    env: { PATH: `${dir}:${process.env.PATH}`, LOG: dir, FAILURES: String(failures) },
  });
  const calls = (name) => {
    try {
      return readFileSync(join(dir, `${name}.log`), "utf8").trimEnd().split("\n");
    } catch (err) {
      if (err.code === "ENOENT") return [];
      throw err;
    }
  };
  return { status: r.status, stdout: r.stdout, stderr: r.stderr, curl: calls("curl"), sleep: calls("sleep") };
}

test("a cache that answers at once is asked once, without a wait", (t) => {
  const r = wait(t, 0);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.curl.length, 1);
  assert.match(r.curl[0], /--connect-timeout 10 --max-time 15 .*https:\/\/cache\.nixos\.org\/nix-cache-info$/);
  assert.deepEqual(r.sleep, []);
});

test("a cache that answers after two failures passes", (t) => {
  const r = wait(t, 2);
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.curl.length, 3);
  assert.deepEqual(r.sleep, ["10", "10"]);
});

test("a cache that never answers ends red after a bounded wait with one line naming it", (t) => {
  const r = wait(t, 1000);
  assert.equal(r.status, 1);
  assert.equal(r.curl.length, 8);
  assert.equal(r.sleep.length, 7);
  assert.equal(r.stdout, "::error::the Nix binary cache https://cache.nixos.org does not answer (8 attempts); Nix was not started\n");
});

test("check-action-pins covers the actions under .github/actions", (t) => {
  const dir = repo(t, {
    ".github/workflows/x.yml": workflow(SETUP),
    ".github/actions/setup-nix/action.yml": "runs:\n  using: composite\n  steps:\n    - uses: owner/repo@v1\n",
    Dockerfile: `FROM alpine@sha256:${"b".repeat(64)}\n`,
    "scripts/.keep": "",
  });
  copyFileSync(join(here, "check-action-pins.sh"), join(dir, "scripts/check-action-pins.sh"));
  const r = spawnSync("sh", [join(dir, "scripts/check-action-pins.sh")], { encoding: "utf8" });
  assert.equal(r.status, 1, r.stdout);
  assert.match(r.stdout, /setup-nix\/action\.yml:4:/);
});
