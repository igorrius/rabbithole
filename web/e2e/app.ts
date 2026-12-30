import { test as base, expect, type Page } from "@playwright/test";
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { makeRepo } from "./repo";

export interface App {
  url: string;
  /** Calls the API the way the page does. */
  api: (method: string, path: string, body?: unknown) => Promise<Response>;
}

async function start(dir: string): Promise<{ app: App; stop: () => void }> {
  const bin = resolve("../bin/rabbithole");
  if (!existsSync(bin)) throw new Error("bin/rabbithole is missing: run make build first");
  const repo = join(dir, "repo");
  makeRepo(repo);
  const p = spawn(bin, ["--no-open", "--no-fetch", "--repo", repo, "main..feature/checkout-limits"], { env: { ...process.env, RABBITHOLE_HOME: join(dir, "home"), XDG_CACHE_HOME: join(dir, "cache") } });
  let log = "";
  p.stderr.on("data", (d) => (log += d));
  const url = await new Promise<string>((ok, fail) => {
    p.stdout.on("data", (d) => {
      const m = /http:\/\/\S+/.exec(String(d));
      if (m) ok(m[0]);
    });
    p.on("exit", () => fail(new Error(`rabbithole stopped: ${log}`)));
  });
  const { origin, searchParams } = new URL(url);
  const headers = { "X-Rabbithole-Token": searchParams.get("t") ?? "", "Content-Type": "application/json" };
  const api: App["api"] = (method, path, body) => fetch(origin + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  for (let i = 0; ; i++) {
    const { state } = (await (await api("GET", "/api/analysis")).json()) as { state: string };
    if (state === "ready") break;
    if (state === "failed" || i > 300) throw new Error(`no analysis: ${state}\n${log}`);
    await new Promise((r) => setTimeout(r, 200));
  }
  return { app: { url, api }, stop: () => p.kill() };
}

/** One running review for all tests of a file. */
export const test = base.extend<{ review: Page }, { app: App }>({
  app: [
    async ({}, use) => {
      const dir = mkdtempSync(join(tmpdir(), "rabbithole-e2e-"));
      const { app, stop } = await start(dir);
      await use(app);
      stop();
      rmSync(dir, { recursive: true, force: true, maxRetries: 3 });
    },
    { scope: "worker", timeout: 120_000 },
  ],
  review: async ({ page, app }, use) => {
    const errors: string[] = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    // The test before may have ended before its last moves were saved, so what it has left
    // depends on how fast it was: a file shown whole, tabs. Every test starts from nothing.
    await app.api("PUT", "/api/place", null);
    const place = page.waitForResponse((r) => r.url().endsWith("/api/place") && r.request().method() === "GET");
    await page.goto(app.url);
    await page.locator(".route-row").first().waitFor();
    // The page is ready for the first move once it knows that there is no place to return to.
    await (await place).finished();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    await use(page);
    expect(errors, "errors on the page").toEqual([]);
  },
});

export { expect };

/** Clicks a word in a line of the code, also one without a color of its own. */
export async function clickWord(page: Page, line: string, text: string): Promise<void> {
  const at = await page.locator(".cm-line", { hasText: line }).first().evaluate((el, text) => {
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const i = new RegExp(`\\b${text}\\b`).exec(n.textContent ?? "")?.index;
      if (i === undefined) continue;
      const r = document.createRange();
      r.setStart(n, i);
      r.setEnd(n, i + text.length);
      const b = r.getBoundingClientRect();
      return { x: b.left + b.width / 2, y: b.top + b.height / 2 };
    }
    throw new Error(`${text} is not in the line`);
  }, text);
  await page.mouse.click(at.x, at.y);
}
