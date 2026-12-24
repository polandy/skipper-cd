#!/usr/bin/env node
// Fails when a workflow job runs Nix without the shared setup (docs/dev/local-ci.md, "Nix in CI").
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), "..");
const workflows = join(root, ".github/workflows");

const SETUP = /uses:\s*\.\/\.github\/actions\/setup-nix\b/;
const INSTALLER = /uses:\s*\S*\/(nix-installer-action|determinate-nix-action|install-nix-action)@/;
const NIX_ACTION = /uses:\s*DeterminateSystems\//;
const NIX_COMMAND = /(^|[\s;&|("'])nix(-(shell|build|env|store|instantiate))?\s/;
const TOOL_FETCH = /(^|[\s;&|("'])(nix\s+(-[^;&|]*\s)?(shell|run)|nix-shell)\s/;
const JOB_KEY = /^( +)["']?([\w-]+)["']?:/;
const NO_BUILD = /--max-jobs[ =]0\b/;

const problems = [];
let nixJobs = 0;

for (const file of readdirSync(workflows).filter((f) => /\.ya?ml$/.test(f))) {
  let inJobs = false;
  let job = null;
  let indent = null;
  const lines = readFileSync(join(workflows, file), "utf8").split("\n");
  for (const [index, raw] of lines.entries()) {
    if (/^\s*#/.test(raw)) continue;
    if (/^\S/.test(raw)) inJobs = raw.startsWith("jobs:");
    if (!inJobs) continue;
    const key = raw.match(JOB_KEY);
    indent ??= key?.[1].length ?? null;
    if (key && key[1].length === indent) {
      job = { name: key[2], setUp: false, nix: false };
      continue;
    }
    const line = raw.replace(/(^|\s)#.*$/, "");
    if (!job || /^\s*(- )?name:/.test(line)) continue;
    const report = (what) => problems.push(`${file}:${index + 1}: job ${job.name} ${what}`);
    if (SETUP.test(line)) job.setUp = true;
    if (INSTALLER.test(line)) report("installs Nix itself; use ./.github/actions/setup-nix");
    else if (NIX_ACTION.test(line) || NIX_COMMAND.test(line)) {
      if (!job.nix) nixJobs++;
      job.nix = true;
      if (!job.setUp) report("runs Nix before the step `uses: ./.github/actions/setup-nix`");
      if (TOOL_FETCH.test(line) && !NO_BUILD.test(line)) report("fetches tools without --max-jobs 0, so it may compile them");
    }
  }
}

if (nixJobs === 0) problems.push(`no job runs Nix under ${workflows}; this check has gone blind`);

if (problems.length > 0) {
  console.log(`ERROR: Nix setup in the workflows:\n  ${problems.join("\n  ")}`);
  process.exit(1);
}
console.log(`OK: ${nixJobs} job(s) run Nix, each behind the shared setup.`);
