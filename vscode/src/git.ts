import { execFile } from "node:child_process";
import { realpath } from "node:fs/promises";
import { isAbsolute, join, relative, sep } from "node:path";
import { follow, hunks } from "./lines";

function git(dir: string, ...args: string[]): Promise<string> {
  return new Promise((ok, fail) =>
    execFile("git", ["-C", dir, ...args], { maxBuffer: 64 << 20, env: { ...process.env, GIT_OPTIONAL_LOCKS: "0" } }, (e, out) => (e ? fail(e) : ok(out))),
  );
}

/** The top folder of the repository a folder is in; null outside of one. */
export const rootOf = (dir: string): Promise<string | null> =>
  git(dir, "rev-parse", "--show-toplevel").then((s) => s.replace(/\r?\n$/, ""), () => null);

/** The path of a file as git writes it; null outside of the repository. */
export async function pathIn(root: string, file: string): Promise<string | null> {
  const [r, f] = await Promise.all([root, file].map((p) => realpath(p).catch(() => p)));
  const path = relative(r, f);
  return path === "" || path === ".." || path.startsWith(`..${sep}`) || isAbsolute(path) ? null : path.split(sep).join("/");
}

/** The file for a path from the page; null if it leads out of the repository. */
export async function fileIn(root: string, path: string): Promise<string | null> {
  const file = join(root, path);
  return (await pathIn(root, file)) === null ? null : file;
}

/**
 * The working copy may differ from the commit under review: finds a line of the commit in
 * it, or with back a line of it in the commit.
 */
export async function moved(root: string, commit: string, path: string, line: number, back = false): Promise<number> {
  if (line < 1 || !/^[0-9a-f]{7,64}$/.test(commit)) return line;
  const diff = await git(root, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-U0", commit, "--", path).catch(() => "");
  return follow(hunks(diff), line, back);
}
