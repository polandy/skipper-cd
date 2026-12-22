import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";

/** How long a SIGKILLed process group may take to be gone before teardown fails. */
export const GROUP_EXIT_DEADLINE_MS = 10_000;

type Proc = { pid: number; ppid: number; pgrp: number };

/** procStat reads state, ppid and pgrp from a /proc/<pid>/stat line, counting past the last ')' of the comm. */
export function procStat(line: string): { state: string; ppid: number; pgrp: number } {
  const fields = line.slice(line.lastIndexOf(")") + 2).split(" ");
  return { state: fields[0], ppid: Number(fields[1]), pgrp: Number(fields[2]) };
}

/** procTable lists the non-zombie processes under procRoot. */
function procTable(procRoot: string): (Proc & { state: string })[] {
  const table = [];
  for (const pid of readdirSync(procRoot)) {
    if (!/^\d+$/.test(pid)) continue;
    let line: string;
    try {
      line = readFileSync(join(procRoot, pid, "stat"), "utf8");
    } catch {
      continue; // exited between the listing and the read
    }
    const stat = procStat(line);
    if (stat.state !== "Z" && stat.state !== "X") table.push({ pid: Number(pid), ...stat });
  }
  return table;
}

/** psTable is procTable for a system without /proc. */
function psTable(): Proc[] {
  return execFileSync("ps", ["-A", "-o", "pid=,ppid=,pgid="], { encoding: "utf8" })
    .trim()
    .split("\n")
    .map((row) => {
      const [pid, ppid, pgrp] = row.trim().split(/\s+/).map(Number);
      return { pid, ppid, pgrp };
    });
}

/** groupAlive reports a non-zombie member of pgid (a non-reaping container PID 1 keeps zombies); no /proc falls back to signal 0. */
export function groupAlive(pgid: number, procRoot = "/proc"): boolean {
  if (!existsSync(procRoot)) return signalReaches(pgid);
  return procTable(procRoot).some((p) => p.pgrp === pgid);
}

/** descendantGroups returns the groups of all descendants of the members of groups. */
function descendantGroups(groups: Set<number>, table: Proc[]): number[] {
  const family = new Set(table.filter((p) => groups.has(p.pgrp)).map((p) => p.pid));
  // A Set visits entries added while iterating, so this walks the whole tree.
  for (const parent of family) {
    for (const p of table) if (p.ppid === parent) family.add(p.pid);
  }
  return table.filter((p) => family.has(p.pid) && !groups.has(p.pgrp)).map((p) => p.pgrp);
}

/** stopTree SIGSTOPs pgid and every group its descendants lead, so none forks or reparents while they are collected. */
function stopTree(pgid: number, procRoot: string): Set<number> {
  const groups = new Set<number>();
  let found = [pgid];
  while (found.length > 0) {
    for (const group of found) {
      groups.add(group);
      signalGroup(group, "SIGSTOP");
    }
    const table = existsSync(procRoot) ? procTable(procRoot) : psTable();
    found = [...new Set(descendantGroups(groups, table))];
  }
  return groups;
}

/** signalGroup signals group pgid; a group already gone is fine. */
function signalGroup(pgid: number, signal: NodeJS.Signals): void {
  try {
    process.kill(-pgid, signal);
  } catch (e) {
    if ((e as NodeJS.ErrnoException).code !== "ESRCH") throw e;
  }
}

function signalReaches(pgid: number): boolean {
  try {
    process.kill(-pgid, 0);
    return true;
  } catch {
    return false;
  }
}

/** killGroup SIGKILLs group pgid and its descendants' groups and resolves once no member runs, so no orphan still writes into the temp tree. */
export async function killGroup(
  pgid: number,
  deadlineMs = GROUP_EXIT_DEADLINE_MS,
  procRoot = "/proc",
): Promise<void> {
  const groups = [...stopTree(pgid, procRoot)];
  for (const group of groups) signalGroup(group, "SIGKILL");
  const deadline = Date.now() + deadlineMs;
  for (const group of groups) {
    while (groupAlive(group, procRoot)) {
      if (Date.now() > deadline) {
        throw new Error(`process group ${group} still running ${deadlineMs}ms after SIGKILL`);
      }
      // No kernel wait exists for a whole group; the SIGKILL is certain to land.
      await sleep(10);
    }
  }
}
