import { type ChildProcess, spawn } from "node:child_process";
import { constants } from "node:fs";
import { access, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { delimiter, join } from "node:path";

export const INSTALL = "curl -fsSL https://raw.githubusercontent.com/igorrius/rabbithole/main/install.sh | sh";

/** Finds the program: where the settings say, on PATH, or where it is usually put. */
export async function findProgram(setting: string, env: NodeJS.ProcessEnv = process.env, home = homedir()): Promise<string | null> {
  const name = process.platform === "win32" ? "rabbithole.exe" : "rabbithole";
  const given = setting.trim().replace(/^~(?=[/\\])/, home);
  const all = given
    ? [given]
    : [...(env.PATH ?? "").split(delimiter).filter(Boolean), join(home, ".local", "bin"), join(home, "go", "bin"), "/usr/local/bin", "/opt/homebrew/bin"].map((d) => join(d, name));
  for (const p of all) {
    if (await access(p, constants.X_OK).then(() => stat(p)).then((s) => s.isFile(), () => false)) return p;
  }
  return null;
}

/** range: as on the command line; empty for the current branch. */
export const argsFor = (root: string, range: string): string[] => ["--no-open", "--attached", "--repo", root, ...(range ? ["--", range] : [])];

export class TooOld extends Error {}

export interface Running {
  url: string;
  stop(): Promise<void>;
}

interface Watch {
  log(text: string): void;
  /** What it is doing before the review opens. */
  progress(line: string): void;
  /** It has ended by itself after the review was open. */
  ended(why: string): void;
  aborted: AbortSignal;
}

/** Starts a review. It ends with stop, and also when the editor is gone and closes its input. */
export function startReview(exe: string, root: string, range: string, w: Watch): Promise<Running> {
  return new Promise((ok, fail) => {
    const p: ChildProcess = spawn(exe, argsFor(root, range), { cwd: root, stdio: ["pipe", "pipe", "pipe"], windowsHide: true });
    let out = "";
    let last = "";
    let all = "";
    let open = false;
    let stopping = false;
    const gone = new Promise<void>((r) => p.once("close", () => r()));
    const stop = async () => {
      stopping = true;
      p.stdin!.end();
      const kill = setTimeout(() => p.kill("SIGKILL"), 8000);
      await gone;
      clearTimeout(kill);
    };
    const abort = () => void stop();
    w.aborted.addEventListener("abort", abort, { once: true });
    p.stdin!.on("error", () => {}); // it may be gone before its input is closed
    p.stderr!.setEncoding("utf8").on("data", (s: string) => {
      w.log(s);
      if (!open) all += s;
      last = s.trim().split("\n").pop() || last;
      if (!open) w.progress(last);
    });
    p.stdout!.setEncoding("utf8").on("data", (s: string) => {
      if (open) return;
      out += s;
      const m = /^(http:\/\/127\.0\.0\.1:\d+\/\S*)\r?\n/m.exec(out);
      if (!m) return;
      open = true;
      w.aborted.removeEventListener("abort", abort);
      ok({ url: m[1], stop });
    });
    p.once("error", (e) => {
      w.aborted.removeEventListener("abort", abort);
      fail(e);
    });
    p.once("close", (code, signal) => {
      w.aborted.removeEventListener("abort", abort);
      if (open) return stopping ? undefined : w.ended(/^rabbithole: (.*)/.exec(last)?.[1] ?? `It has ended with ${signal ?? `code ${code}`}.`);
      if (/flag provided but not defined: -attached/.test(all)) return fail(new TooOld("This rabbithole is too old for the extension."));
      fail(new Error(last.replace(/^rabbithole: /, "") || `rabbithole has ended with ${signal ?? `code ${code}`}`));
    });
    if (w.aborted.aborted) abort();
  });
}

/** The commit under review; it changes when the reviewer takes in new ones. Empty if unknown. */
export interface Version {
  head: string;
  /** Where git finds the commit if it is not in the repository; see moved. */
  alternates: string;
}

export async function versionOf(url: string): Promise<Version> {
  const { origin, searchParams } = new URL(url);
  try {
    const res = await fetch(`${origin}/api/review`, { headers: { "X-Rabbithole-Token": searchParams.get("t") ?? "" }, signal: AbortSignal.timeout(3000) });
    const { head, alternates } = (res.ok ? await res.json() : {}) as { head?: unknown; alternates?: unknown };
    return { head: String(head ?? ""), alternates: String(alternates ?? "") };
  } catch {
    return { head: "", alternates: "" };
  }
}
