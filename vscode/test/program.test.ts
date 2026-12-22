import assert from "node:assert/strict";
import { chmodSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";
import { argsFor, findProgram, startReview, TooOld } from "../src/program";

const dir = mkdtempSync(join(tmpdir(), "rabbithole-vscode-"));
after(() => rmSync(dir, { recursive: true, force: true }));
let n = 0;
function program(script: string): string {
  const d = join(dir, String(n++));
  mkdirSync(d);
  const p = join(d, "rabbithole");
  writeFileSync(p, `#!/bin/sh\n${script}\n`);
  chmodSync(p, 0o755);
  return p;
}
const watch = (aborted = new AbortController().signal) => {
  const seen = { log: "", progress: [] as string[], ended: [] as string[] };
  return { seen, log: (s: string) => (seen.log += s), progress: (s: string) => seen.progress.push(s), ended: (s: string) => seen.ended.push(s), aborted };
};

test("finds the program", async () => {
  const p = program("true");
  assert.equal(await findProgram("", { PATH: `/nowhere:${join(p, "..")}` }, dir), p);
  assert.equal(await findProgram(p, { PATH: "" }, dir), p);
  assert.equal(await findProgram(join(dir, "missing"), { PATH: join(p, "..") }, dir), null);
  assert.equal(await findProgram(dir, {}, dir), null);
});

test("a range is never taken for a flag", () => {
  assert.deepEqual(argsFor("/r", "").slice(-2), ["--repo", "/r"]);
  assert.deepEqual(argsFor("/r", "--port=1").slice(-2), ["--", "--port=1"]);
});

test("runs until it is stopped", async () => {
  const w = watch();
  const r = await startReview(program("echo Reading >&2; sleep 0.1; echo http://127.0.0.1:123/?t=ab; cat >/dev/null; echo bye >&2"), dir, "", w);
  assert.equal(r.url, "http://127.0.0.1:123/?t=ab");
  assert.deepEqual(w.seen.progress, ["Reading"]);
  await r.stop();
  assert.match(w.seen.log, /bye/);
  assert.deepEqual(w.seen.ended, []);
});

test("tells why there is no review", async () => {
  await assert.rejects(startReview(program("echo 'rabbithole: no such branch' >&2; exit 1"), dir, "x", watch()), /^Error: no such branch$/);
  await assert.rejects(startReview(program("echo 'flag provided but not defined: -attached' >&2; echo Usage >&2; exit 2"), dir, "", watch()), TooOld);
  await assert.rejects(startReview(join(dir, "missing"), dir, "", watch()), /ENOENT/);
});

test("tells when it has ended by itself", async () => {
  const w = watch();
  await startReview(program("echo http://127.0.0.1:123/?t=ab; sleep 0.1; echo 'rabbithole: out of memory' >&2; exit 3"), dir, "", w);
  await startReview(program("echo Indexed >&2; echo http://127.0.0.1:123/?t=ab; sleep 0.1; exit 3"), dir, "", w);
  await new Promise((r) => setTimeout(r, 400));
  assert.deepEqual(w.seen.ended, ["out of memory", "It has ended with code 3."]);
});

test("is stopped before the review is open", async () => {
  const c = new AbortController();
  const started = startReview(program("cat >/dev/null"), dir, "", watch(c.signal));
  c.abort();
  await assert.rejects(started);
});
