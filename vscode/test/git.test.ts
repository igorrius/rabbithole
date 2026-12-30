import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";
import { fileIn, moved, pathIn, rootOf } from "../src/git";

const dir = mkdtempSync(join(tmpdir(), "rabbithole-vscode-"));
after(() => rmSync(dir, { recursive: true, force: true }));
const repo = join(dir, "repo");
mkdirSync(join(repo, "in"), { recursive: true });
const git = (...args: string[]) => String(execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", ...args], { cwd: repo }));
git("init", "-q");
writeFileSync(join(repo, "in/a.go"), "1\n2\n3\n");
git("add", "-A");
git("commit", "-qm", "x");
const head = git("rev-parse", "HEAD").trim();

test("finds the repository and the paths in it", async () => {
  const root = (await rootOf(join(repo, "in")))!;
  assert.equal(await pathIn(root, join(repo, "in", "a.go")), "in/a.go");
  assert.equal(await pathIn(root, join(dir, "b.go")), null);
  assert.equal(await rootOf(join(dir, "missing")), null);
});

test("does not leave the repository", async () => {
  writeFileSync(join(dir, "secret"), "");
  symlinkSync(join(dir, "secret"), join(repo, "link"));
  assert.equal(await fileIn(repo, "../secret"), null);
  assert.equal(await fileIn(repo, "link"), null);
  assert.equal(await fileIn(repo, "in/a.go"), join(repo, "in/a.go"));
});

test("follows a line to the working copy and back", async () => {
  writeFileSync(join(repo, "in/a.go"), "new\n1\n2\n3\n");
  assert.equal(await moved(repo, head, "in/a.go", 2), 3);
  assert.equal(await moved(repo, head, "in/a.go", 3, true), 2);
  assert.equal(await moved(repo, "--output=x", "in/a.go", 3), 3);
  assert.equal(await moved(repo, head, "in/a.go", 0), 0);
});

test("reads a commit that is kept outside of the repository", async () => {
  const objects = join(dir, "objects");
  mkdirSync(objects);
  writeFileSync(join(repo, "in/a.go"), "0\n1\n2\n3\n");
  const run = (...args: string[]) =>
    String(execFileSync("git", ["-c", "user.name=t", "-c", "user.email=t@example.com", ...args], { cwd: repo, env: { ...process.env, GIT_INDEX_FILE: join(dir, "index"), GIT_OBJECT_DIRECTORY: objects, GIT_ALTERNATE_OBJECT_DIRECTORIES: join(repo, ".git/objects") } })).trim();
  run("add", "-A");
  const own = run("commit-tree", run("write-tree"), "-p", head, "-m", "x");
  writeFileSync(join(repo, "in/a.go"), "new\n0\n1\n2\n3\n");
  assert.equal(await moved(repo, own, "in/a.go", 2, false, objects), 3);
  assert.equal(await moved(repo, own, "in/a.go", 2), 2);
});
