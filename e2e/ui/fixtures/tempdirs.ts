import { mkdtempSync, rmSync, existsSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

/** TempDirs creates and remembers temp dirs so a run can remove every one and a test can assert none leaks. */
export class TempDirs {
  private readonly paths: string[] = [];

  create(prefix: string): string {
    const dir = mkdtempSync(join(tmpdir(), prefix));
    this.paths.push(dir);
    return dir;
  }

  created(): readonly string[] {
    return this.paths;
  }

  /** remove deletes one recorded dir; safe to call twice. */
  remove(dir: string): void {
    rmSync(dir, { recursive: true, force: true });
  }

  removeAll(): void {
    for (const dir of this.paths) this.remove(dir);
  }

  /** leaked lists the recorded dirs that still exist. */
  leaked(): string[] {
    return this.paths.filter((p) => existsSync(p));
  }

  /** with runs fn on a fresh dir and removes it afterwards, even when fn throws. */
  async with<T>(prefix: string, fn: (dir: string) => Promise<T> | T): Promise<T> {
    const dir = this.create(prefix);
    try {
      return await fn(dir);
    } finally {
      this.remove(dir);
    }
  }
}

/** workspaces records every dir the harness scaffolds in this process. */
export const workspaces = new TempDirs();
