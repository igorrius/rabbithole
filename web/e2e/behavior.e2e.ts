import type { Locator, Page } from "@playwright/test";
import { clickWord, expect, test } from "./app";

const CHECKOUT = "internal/application/checkout/checkout.go";

const open = async (page: Page, path: string) => {
  await page.locator(`.tree-file[title="${path}"]`).click();
  await page.locator(".ctx-callers").first().waitFor();
};

/** The middle of a word in the code. */
const word = (page: Page, line: string, text: string) => page.locator(".cm-line", { hasText: line }).first().locator("span", { hasText: new RegExp(`^${text}$`) }).first();

const READY = { program: "", version: "", problem: "", detail: "", fix: "" };

/** Settings kept by the test instead of the server; returns what was sent. */
async function fakeSettings(page: Page, recent: { provider: string; id: string }[] = []): Promise<unknown[]> {
  const none = { provider: "", model: "", fastProvider: "", fastModel: "", explainLanguage: "", reportLanguage: "" };
  let defaults = { ...none, provider: "claude", model: "opus", explainLanguage: "uk", reportLanguage: "en" };
  const sent: unknown[] = [];
  await page.route("**/api/settings", async (r) => {
    let review = none;
    if (r.request().method() === "PUT") {
      const body = r.request().postDataJSON() as { review: typeof none; makeDefault: boolean };
      sent.push(body);
      ({ review } = body);
      if (body.makeDefault) defaults = review;
    }
    const set = Object.fromEntries(Object.entries(review).filter(([, v]) => v));
    await r.fulfill({ json: { review, defaults, effective: { ...defaults, ...set }, languages: ["uk", "en"], recent } });
  });
  return sent;
}

const openSettings = async (page: Page) => {
  await page.locator(".ide-right").getByRole("button", { name: "Settings", exact: true }).click();
  return page.locator(".settings");
};

test("how to connect a provider is in sight while there is none", async ({ review: page }) => {
  let problem = "not-set-up";
  await page.route("**/api/providers*", (r) =>
    r.fulfill({ json: ["first", "second"].map((id) => ({ id, name: id, models: [], status: { ...READY, problem: id === "first" ? problem : "not-set-up", fix: `rabbithole init --provider ${id}` } })) }),
  );
  await fakeSettings(page);
  const settings = await openSettings(page);
  await expect(settings.getByText("rabbithole init --provider first")).toBeVisible();
  problem = "";
  await settings.getByRole("button", { name: "Check again" }).click();
  await expect(settings.locator(".settings-provider", { hasText: "first" })).toContainText("ready");
  await expect(settings.getByText("rabbithole init --provider second")).toBeHidden();
});

test("questions are answered by a model of another provider", async ({ review: page }) => {
  const asked: string[] = [];
  await page.route("**/api/providers*", (r) => {
    asked.push(new URL(r.request().url()).search);
    return r.fulfill({
      json: [
        { id: "claude", name: "Claude", models: [{ id: "opus", name: "Opus", subscription: true }], status: { ...READY, program: "Claude Code", version: "2.1.0" } },
        { id: "fake", name: "Fake AI", experimental: true, models: [{ id: "~fake/large", name: "Large", context: 1_000_000, price: { input: 2.5, output: 10 } }], modelsError: "the server is down", status: READY },
        { id: "third", name: "Third", models: [{ id: "x", name: "Unreachable" }], status: { ...READY, problem: "not-set-up", fix: "rabbithole init --provider third" } },
        { id: "fourth", name: "Fourth", models: [], status: { ...READY, problem: "signed-out", detail: "The key does not work any more", fix: "rabbithole init" } },
      ],
    });
  });
  const sent = await fakeSettings(page, [{ provider: "fake", id: "~fake/large" }]);
  const settings = await openSettings(page);
  const provider = (name: string) => settings.locator(".settings-provider", { hasText: name });
  await expect(provider("Claude")).toContainText("ready");
  await expect(provider("Fake AI")).toContainText("the server is down");
  await expect(provider("Fake AI")).toContainText("experimental");
  await expect(provider("Claude")).not.toContainText("experimental");
  await expect(provider("Fourth")).toContainText("signed out");
  await expect(provider("Third")).toBeHidden(); // it only takes space until it is wanted
  await settings.getByRole("button", { name: "Connect a provider" }).click();
  await expect(provider("Third")).toContainText("rabbithole init --provider third");
  await settings.getByRole("button", { name: "Connect a provider" }).click();
  await expect(provider("Third")).toBeHidden();
  await expect(settings).toContainText("Claude · subscription");

  const fast = settings.getByRole("button", { name: "Model for explanations and questions: fast" });
  await expect(fast).toHaveText("The same as above");
  await fast.click();
  await expect(page.locator(".qo-group")).toHaveText(["Recent", "All models"]);
  await expect(page.locator(".qo")).not.toContainText("Unreachable");
  await page.keyboard.type("large");
  await expect(page.locator(".qo-row")).toContainText("$2.50 / $10 · 1M");
  await page.keyboard.press("Enter");
  await expect(fast).toHaveText("Large");
  await expect(settings).toContainText("Fake AI · experimental · $2.50 in, $10 out for a million tokens · 1M context");
  await settings.getByRole("button", { name: "Save" }).click();
  await expect(settings).toContainText("✓ Saved");
  expect(sent).toEqual([{ review: { provider: "", model: "", fastProvider: "fake", fastModel: "~fake/large", explainLanguage: "", reportLanguage: "" }, makeDefault: false }]);

  await settings.getByRole("button", { name: "Check again" }).click();
  await expect.poll(() => asked).toEqual(["", "?refresh=1"]);
});

test("a saved choice can be kept for new reviews afterwards", async ({ review: page }) => {
  await page.route("**/api/providers*", (r) =>
    r.fulfill({ json: [{ id: "claude", name: "Claude", models: [{ id: "opus", name: "Opus" }, { id: "sonnet", name: "Sonnet" }], status: READY }] }),
  );
  const sent = await fakeSettings(page);
  const settings = await openSettings(page);
  const save = settings.getByRole("button", { name: "Save" });
  const usual = settings.getByRole("checkbox", { name: "Use for new reviews" });
  // What new reviews use already is told, and there is nothing to choose.
  await expect(usual).toBeChecked();
  await expect(usual).toBeDisabled();

  await settings.getByRole("button", { name: "Model for the overview: thorough" }).click();
  await page.keyboard.type("sonnet");
  await page.keyboard.press("Enter");
  await expect(usual).not.toBeChecked();
  await save.click();
  await expect(settings).toContainText("✓ Saved");
  await expect(save).toBeDisabled();

  await usual.check();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(settings).toContainText("✓ Saved");
  expect(sent.map((s) => (s as { makeDefault: boolean }).makeDefault)).toEqual([false, true]);
  await expect(save).toBeDisabled();
  await expect(usual).toBeChecked();
  await expect(usual).toBeDisabled();
});

test("a model is tried with one click", async ({ review: page }) => {
  await page.route("**/api/providers", (r) => r.fulfill({ json: [{ id: "claude", name: "Claude", models: [{ id: "opus", name: "Opus" }], status: READY }] }));
  await fakeSettings(page);
  let result = { problem: "", detail: "", tookMs: 1240, cost: 0.0002 };
  const asked: unknown[] = [];
  await page.route("**/api/providers/claude/check", (r) => {
    asked.push(r.request().postDataJSON());
    return r.fulfill({ json: result });
  });
  const settings = await openSettings(page);
  await settings.getByRole("button", { name: "Check", exact: true }).click();
  await expect(settings).toContainText("✓ It answers: 1.2 s, $0.0002");
  result = { problem: "unknown-model", detail: "No such model.", tookMs: 10, cost: 0 };

  // A name that is not in the list.
  await settings.getByRole("button", { name: "Other…" }).first().click();
  const save = settings.getByRole("button", { name: "Save" });
  await expect(save).toBeDisabled();
  await settings.getByRole("textbox", { name: "Model for the overview: thorough" }).fill("opus-99");
  await expect(settings).not.toContainText("It answers");
  await expect(save).toBeEnabled();
  await settings.getByRole("button", { name: "Check", exact: true }).click();
  await expect(settings).toContainText("This model is not available. No such model.");
  expect(asked).toEqual([{ model: "opus" }, { model: "opus-99" }]);

  // Giving up on typing brings the earlier one back.
  await settings.getByRole("textbox", { name: "Model for the overview: thorough" }).fill("");
  await settings.getByTitle("Back to the list").click();
  await expect(settings.getByRole("button", { name: "Model for the overview: thorough" })).toHaveText("Opus");
});

test("a model that may lack tools is tried as soon as it is chosen", async ({ review: page }) => {
  await page.route("**/api/providers", (r) =>
    r.fulfill({
      json: [
        { id: "claude", name: "Claude", models: [{ id: "opus", name: "Opus" }, { id: "haiku", name: "Haiku" }], status: READY },
        { id: "api-ollama", name: "Ollama", models: [{ id: "gemma:2b", name: "gemma:2b" }], triesTools: true, status: READY },
      ],
    }),
  );
  await fakeSettings(page);
  const asked: unknown[] = [];
  await page.route("**/api/providers/*/check", (r) => {
    asked.push(r.request().postDataJSON());
    return r.fulfill({ json: { problem: "no-tools", detail: "It only wrote text.", tookMs: 10, cost: 0 } });
  });
  const settings = await openSettings(page);
  const model = settings.getByRole("button", { name: "Model for the overview: thorough" });
  const pick = async (name: string) => {
    await model.click();
    await page.keyboard.type(name);
    await page.keyboard.press("Enter");
    await expect(model).toHaveText(new RegExp(name, "i"));
  };
  await pick("gemma");
  await expect(settings).toContainText("This model cannot use tools, so it cannot read the code.");
  await pick("haiku"); // this provider has only models with tools
  await expect(settings).not.toContainText("cannot use tools");
  expect(asked).toEqual([{ model: "gemma:2b" }]);
});

test("a model is found among hundreds, also those that keep data", async ({ review: page }) => {
  const models = Array.from({ length: 300 }, (_, i) => ({ id: `vendor/model-${i}`, name: `Vendor: Model ${i}` }));
  let allowRetention = false;
  await page.route("**/api/providers", (r) =>
    r.fulfill({ json: [{ id: "many", name: "Many", allowRetention, models: allowRetention ? [...models, { id: "other/keeps", name: "Other: Keeps data" }] : models, status: READY }] }),
  );
  await page.route("**/api/providers/many", async (r) => {
    ({ allowRetention } = r.request().postDataJSON() as { allowRetention: boolean });
    await r.fulfill({ status: 204 });
  });
  const settings = await openSettings(page);
  const model = settings.getByRole("button", { name: "Model for the overview: thorough" });
  await model.click();
  await page.keyboard.type("model 217");
  await expect(page.locator(".qo-row")).toHaveCount(1);
  await page.keyboard.press("Enter");
  await expect(page.locator(".qo")).toHaveCount(0);
  await expect(model).toHaveText("Vendor: Model 217");
  await expect(settings).not.toContainText("✓ Saved"); // Enter chose a model and did nothing else

  const only = page.getByLabel("Only services that keep no data");
  await expect(only).toBeChecked();
  await only.click();
  await expect(only).not.toBeChecked();
  await model.click();
  await page.keyboard.type("keeps");
  await expect(page.locator(".qo-row")).toHaveText(/Other: Keeps data/);
  await page.keyboard.press("Escape");
  await expect(model).toHaveText("Vendor: Model 217");
});

test("routes are found by path and by a function on the way", async ({ review: page }) => {
  await page.keyboard.press("s");
  await page.keyboard.type("refunds post");
  await expect(page.locator(".route-row.entry")).toHaveCount(1);
  await expect(page.locator(".route-row.entry .route-path")).toContainText("/refunds/{id}/actions");
  await expect(page.locator(".route-part")).toHaveCount(0);
  await page.locator(".route-search").fill("validateand customers");
  await expect(page.locator(".route-row", { hasText: "checkout.ValidateAndCalculateTotals" }).first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.locator(".route-search")).toHaveValue("");
  await expect(page.locator(".route-row.entry")).toHaveCount(13);
});

test.describe("a row shown whole, because it does not fit", () => {
  /** Where the mouse goes: like a person, over the row and then along it. */
  const center = async (l: Locator) => {
    const b = (await l.boundingBox())!;
    return [b.x + b.width / 2, b.y + b.height / 2] as const;
  };
  const showWhole = async (page: Page, row: Locator) => {
    const b = (await row.boundingBox())!;
    await page.mouse.move(b.x + 40, b.y + b.height / 2);
    await expect(page.locator(".row-full")).toBeVisible();
  };

  test("the tag of its module can be clicked", async ({ review: page }) => {
    await showWhole(page, page.locator(".ide-left .route-row.entry").first());
    const tag = page.locator(".row-full .route-kind");
    const [x, y] = await center(tag);
    expect(x, "the tag is outside of the panel").toBeGreaterThan((await page.locator(".ide-left").boundingBox())!.width);
    await page.mouse.move(x, y, { steps: 25 }); // across the splitter too
    await expect(page.locator(".row-full")).toBeVisible();
    await page.mouse.click(x, y);
    await expect(page.locator(".modules")).toBeVisible();
    await expect(page.locator(".module-row.sel")).toContainText("HTTP");
  });

  test("it can be clicked like the row itself", async ({ review: page }) => {
    const row = page.locator(".ide-left .route-row.entry").nth(1);
    await showWhole(page, row);
    const b = (await page.locator(".row-full").boundingBox())!;
    await page.mouse.move(b.x + b.width - 70, b.y + b.height / 2, { steps: 25 });
    await page.mouse.down();
    await expect(page.locator(".route-tree")).toBeFocused(); // until the code has arrived and takes the focus
    await page.mouse.up();
    await expect(row).toHaveClass(/active/);
  });

  test("files are marked and kept open through it", async ({ review: page }) => {
    const splitter = (await page.locator(".edge-left").boundingBox())!;
    await page.mouse.move(splitter.x, 600);
    await page.mouse.down();
    await page.mouse.move(120, 600, { steps: 5 });
    await page.mouse.up();
    const row = page.locator(`.ide-left .tree-file[title="${CHECKOUT}"]`);
    await row.scrollIntoViewIfNeeded();
    await showWhole(page, row);
    await page.mouse.dblclick(...(await center(page.locator(".row-full .fname"))));
    await expect(page.locator(".tab", { hasText: "checkout.go" })).toBeVisible();
    await expect(page.locator(".tab.passing", { hasText: "checkout.go" })).toHaveCount(0);

    for (const done of [true, false]) {
      await showWhole(page, row);
      await page.mouse.click(...(await center(page.locator(".row-full .mark"))));
      await expect(row.locator(".mark-done")).toHaveCount(done ? 1 : 0);
    }
    await page.locator(".ide-center > .tabs-bar .tab", { hasText: "checkout.go" }).click({ button: "middle" }); // the next test starts without it
    await expect(page.locator(".ide-center > .tabs-bar .tab", { hasText: "checkout.go" })).toHaveCount(0);
  });

  test("it leaves with the mouse and does not stop the wheel or the splitter", async ({ review: page }) => {
    const row = page.locator(".ide-left .route-row.entry").first();
    const full = page.locator(".row-full");
    await showWhole(page, row);
    await page.mouse.move(900, 500);
    await expect(full).toHaveCount(0);

    await page.setViewportSize({ width: 1280, height: 420 });
    await showWhole(page, row);
    await page.mouse.wheel(0, 60);
    await expect.poll(() => page.locator(".route-tree").evaluate((e) => e.scrollTop)).toBeGreaterThan(0);
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.mouse.move(900, 500);
    await page.locator(".route-tree").evaluate((e) => e.scrollTo(0, 0));

    const panel = page.locator(".ide-left");
    const { width } = (await panel.boundingBox())!;
    await showWhole(page, page.locator(".ide-left .route-row.entry").nth(3));
    const y = (await full.boundingBox())!.y + 11;
    await page.mouse.move(width - 1, y, { steps: 10 });
    await page.mouse.down();
    await page.mouse.move(width + 59, y, { steps: 5 });
    await page.mouse.up();
    expect((await panel.boundingBox())!.width).toBeGreaterThan(width + 40);
  });
});

test("a path of the dive has every place once", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const used = page.locator(".ctx-callers a", { hasText: "checkout.ValidateAndCalculateTotals" }).first();
  for (let i = 0; i < 4; i++) {
    await used.click();
    await page.waitForTimeout(100);
  }
  await expect(page.locator(".crumb")).toHaveText(["checkout.go", "checkout.ValidateAndCalculateTotals"]);
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page.locator(".crumb")).toHaveText(["checkout.go"]);
});

test("one click moves the highlight, a click beside the code removes it", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const marked = page.locator(".cm-picked");
  await word(page, "func ValidateAndCalculateTotals", "ValidateAndCalculateTotals").click();
  await expect(marked.first()).toContainText("ValidateAndCalculateTotals");
  const other = page.locator(".cm-line", { hasText: "const Limit = 20" }).first();
  const box = (await other.boundingBox())!;
  await page.mouse.click(box.x + 60, box.y + 8);
  await expect(marked.first()).toContainText("Limit");
  await page.mouse.click(box.x + 400, box.y + 8);
  await expect(marked).toHaveCount(0);
});

test("a name in its own declaration has no Definition button", async ({ review: page, app }) => {
  await page.setViewportSize({ width: 1280, height: 1000 }); // a file just opened goes back to its place when scrolled
  await open(page, CHECKOUT);
  const button = (name: string) => page.locator(".pick-bar").getByRole("button", { name, exact: true });
  await word(page, "const Limit = 20", "Limit").click();
  await expect(page.locator(".cm-picked").first()).toContainText("Limit");
  await expect(button("Definition")).toHaveCount(0);
  await word(page, "return quantity * price(ctx)", "price").click();
  await expect(button("Definition")).toBeVisible();
  await word(page, "const Limit = 20", "Limit").click();
  await expect(page.locator(".cm-picked").first()).toContainText("Limit");
  await expect(button("Definition")).toHaveCount(0);
  await button("Usages").click();
  await expect(page.getByText(/^Usages of .*Limit/)).toBeVisible();

  const type = await app.api("GET", "/api/fragment?path=internal/domain/orders/model.go&line=4&col=7&toLine=4&toCol=7"); // type Order struct
  expect((await type.json()).levels[0]).toMatchObject({ text: "Order", declared: true });
});

test.describe("the question never covers the highlighted code", () => {
  /** Highlights more and more code; what covers it at each step. */
  const widen = async (page: Page) => {
    const bar = page.locator(".pick-bar.asking");
    const more = bar.getByRole("button", { name: "More code" });
    const steps: { lines: number; covered: number; hidden: number }[] = [];
    for (;;) {
      await page.waitForTimeout(100); // the place follows scrolling
      await expect(bar).toBeVisible();
      steps.push(
        await page.evaluate(() => {
          const b = document.querySelector(".pick-bar")!.getBoundingClientRect();
          const area = document.querySelector(".diff-host > .cm-editor .cm-scroller")!.getBoundingClientRect();
          const all = [...document.querySelectorAll(".cm-picked")].map((e) => e.getBoundingClientRect());
          return {
            lines: new Set(all.map((r) => Math.round(r.top))).size,
            covered: all.filter((r) => r.left < b.right && r.right > b.left && r.top < b.bottom && r.bottom > b.top).length,
            hidden: all.filter((r) => r.top < area.top - 1 || r.bottom > area.bottom + 1).length,
          };
        }),
      );
      if (!(await more.isVisible())) return steps;
      await more.click();
    }
  };
  for (const height of [950, 720])
    test(`in a window ${height} high`, async ({ review: page }) => {
      await page.setViewportSize({ width: 1280, height });
      await page.route("**/api/guide/ask", (r) => r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders." })}\n\n` })); // the guide is set up
      await page.reload();
      await open(page, CHECKOUT);
      await word(page, "if quantity < 1", "1").click();
      await page.locator(".pick-bar").getByRole("button", { name: "Ask", exact: true }).click();
      const steps = await widen(page);
      expect(Math.max(...steps.map((s) => s.lines))).toBeGreaterThan(5);
      expect(steps.filter((s) => s.covered || s.hidden), JSON.stringify(steps)).toEqual([]);
      await page.screenshot({ path: `e2e/out/question-${height}.png` });
    });
});

test("the code asked about stays in sight while the notes of a file just opened settle", async ({ review: page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.addInitScript(() => {
    // Frames come slowly, as on a busy computer: the editor holds its place for long.
    window.requestAnimationFrame = (f) => window.setTimeout(() => f(performance.now()), 80);
    window.cancelAnimationFrame = (id) => window.clearTimeout(id);
  });
  await page.route("**/api/guide/ask", (r) => r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders." })}\n\n` })); // the guide is set up
  await page.reload();
  await open(page, CHECKOUT);
  await word(page, "if quantity < 1", "1").click();
  await page.locator(".pick-bar").getByRole("button", { name: "Ask", exact: true }).click();
  await expect(page.locator(".pick-bar.asking")).toBeVisible();
  await page.waitForTimeout(1500); // until nothing is held any more
  const outside = await page.evaluate(() => {
    const area = document.querySelector(".diff-host > .cm-editor .cm-scroller")!.getBoundingClientRect();
    const r = document.querySelector(".cm-picked")!.getBoundingClientRect();
    return Math.max(0, Math.round(area.top - r.top), Math.round(r.bottom - area.bottom));
  });
  expect(outside).toBe(0);
});

for (const how of ["click", "drag"])
  test(`the first ${how} in a block just opened picks its code`, async ({ review: page }) => {
    await page.setViewportSize({ width: 1280, height: 1000 });
    await page.reload();
    await page.locator('.tree-file[title="internal/interface/http/handlers/handlers.go"]').click();
    await page.locator('.ctx-toggle[aria-expanded="false"]').first().click(); // it takes the focus from the code
    const name = page.locator(".ctx-code [data-i]", { hasText: /^quantity$/ }).first();
    await name.waitFor();
    await page.waitForTimeout(500); // the block has its height
    const box = (await name.boundingBox())!;
    const y = box.y + box.height / 2;
    await page.mouse.move(box.x + 2, y);
    await page.mouse.down();
    await page.waitForTimeout(100); // a hand is not as fast as a program
    if (how === "drag") await page.mouse.move(box.x + box.width - 2, y, { steps: 4 });
    await page.mouse.up();
    await expect(page.locator(".pick-bar").getByRole("button", { name: "Usages", exact: true })).toBeVisible({ timeout: 3000 });
  });

test("code clicked in a file just opened stays where it was clicked", async ({ review: page }) => {
  await page.setViewportSize({ width: 1280, height: 600 }); // the line is below the edge
  await page.addInitScript(() => {
    window.requestAnimationFrame = (f) => window.setTimeout(() => f(performance.now()), 80); // as on a busy computer
    window.cancelAnimationFrame = (id) => window.clearTimeout(id);
  });
  await page.reload();
  await open(page, CHECKOUT);
  const line = page.locator(".cm-line", { hasText: "if quantity < 1" }).first();
  const top = () => line.evaluate((e) => Math.round(e.getBoundingClientRect().top));
  await line.click({ position: { x: 60, y: 8 } }); // scrolls to it first, without a wheel, as a scroll bar does
  const clicked = await top();
  await page.waitForTimeout(1500); // until nothing is held any more
  expect(Math.abs((await top()) - clicked)).toBeLessThanOrEqual(2);
  await expect(page.locator(".cm-picked").first()).toBeInViewport();
});

test("code asked about in a block between the lines is scrolled into sight", async ({ review: page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.route("**/api/guide/ask", (r) => r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders." })}\n\n` })); // the guide is set up
  await page.reload();
  await page.locator('.tree-file[title="internal/interface/http/handlers/handlers.go"]').click();
  await page.locator('.ctx-toggle[aria-expanded="false"]').first().click();
  const name = page.locator(".ctx-code [data-i]", { hasText: /^quantity$/ }).first();
  await name.waitFor();
  await page.waitForTimeout(500); // the block has its height
  // How far the name goes past the lower edge of the code.
  const past = () => name.evaluate((e) => Math.round(e.getBoundingClientRect().bottom - e.closest(".cm-scroller")!.getBoundingClientRect().bottom));
  await page.setViewportSize({ width: 1280, height: 720 + (await past()) - 4 }); // the edge cuts the name; the handle between the panels takes a part of the rest
  await expect.poll(past).toBe(4);
  const box = (await name.boundingBox())!;
  await page.mouse.click(box.x + box.width / 2, box.y + 2, { delay: 60 });
  await page.locator(".pick-bar").getByRole("button", { name: "Ask", exact: true }).click();
  await expect(page.locator(".pick-bar.asking")).toBeVisible();
  await expect.poll(past).toBeLessThanOrEqual(0);
});

test("the list of usages is filtered by typing and closed with one Esc", async ({ review: page }) => {
  await open(page, CHECKOUT);
  await word(page, "func ValidateAndCalculateTotals", "ValidateAndCalculateTotals").click();
  await page.keyboard.press("u");
  const rows = page.locator(".usages .qo-row");
  await expect(rows).toHaveCount(9);
  await page.keyboard.type("_test");
  await expect(rows).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(page.locator(".usages")).toHaveCount(0);
});

test("test files have a background of their own", async ({ review: page }) => {
  const look = (l: Locator) => l.evaluate((e) => (({ backgroundColor, backgroundImage }) => backgroundColor + backgroundImage)(getComputedStyle(e)));
  await open(page, CHECKOUT);
  await word(page, "func ValidateAndCalculateTotals", "ValidateAndCalculateTotals").click();
  await page.keyboard.press("u");
  const rows = page.locator(".usages .qo-row");
  const inTest = rows.filter({ hasText: "checkout_test.go" });
  await rows.filter({ hasText: "handlers.go" }).first().hover(); // selects it
  const plain = await look(inTest);
  expect(plain).not.toBe(await look(rows.filter({ hasText: "handlers.go" }).nth(1)));
  await inTest.hover();
  await expect(inTest).toHaveClass(/sel/);
  expect(await look(inTest), "the selection stays visible").not.toBe(plain);
  await page.keyboard.press("Escape");

  await page.getByRole("tab", { name: "All files" }).click();
  const files = page.locator(".tree-file");
  const test = files.filter({ hasText: "checkout_test.go" });
  expect(await look(test)).not.toBe(await look(page.locator('.tree-file[title="README.md"]')));
  await page.getByRole("tab", { name: /^Changed/ }).click();
});

test("a file that was only looked at leaves no tab", async ({ app, review: page }) => {
  const file = (path: string) => page.locator(`.tree-file[title="${path}"]`);
  const tabs = page.locator(".ide-center > .tabs-bar .tab");
  const closeAll = async () => {
    for (let n = await tabs.count(); n > 0; n--) {
      await tabs.first().locator(".close").click();
      await expect(tabs).toHaveCount(n - 1);
    }
  };
  const names = () => tabs.evaluateAll((all) => all.map((t) => t.getAttribute("title")!.split("\n")[0].split("/").pop()));
  const handlers = "internal/interface/http/handlers/handlers.go";
  await closeAll();
  await file(CHECKOUT).click();
  await expect(tabs.first()).toHaveClass(/passing/);
  await file(handlers).click();
  await expect.poll(names).toEqual(["handlers.go"]);

  // Kept with a double click, also after the page is loaded again.
  await file(CHECKOUT).dblclick();
  await expect(tabs.first()).not.toHaveClass(/passing/);
  await file("README.md").click();
  await expect.poll(names).toEqual(["checkout.go", "README.md"]);
  await page.waitForTimeout(700); // the place is saved shortly after
  await page.reload();
  await file(handlers).click();
  await expect.poll(names).toEqual(["checkout.go", "handlers.go"]);

  // A comment keeps it, until the file is reviewed.
  await page.locator(".cm-line", { hasText: "ValidateAndCalculateTotals(r.Context(), 2)" }).first().click();
  await page.keyboard.press("c");
  await page.locator(".comment-box textarea").fill("Why two?");
  await page.keyboard.press("Control+Enter");
  await expect(page.locator(".comment-card", { hasText: "Why two?" })).toBeVisible();
  await file("README.md").click();
  await expect.poll(names).toEqual(["checkout.go", "handlers.go", "README.md"]);
  await tabs.filter({ hasText: "handlers.go" }).click();
  await page.keyboard.press("Shift+R"); // goes on to the next file
  await expect.poll(names).toEqual(["checkout.go", "monthly_report.py"]);

  for (const id of Object.keys((await (await app.api("GET", "/api/reviewed")).json()) as object)) await app.api("DELETE", `/api/reviewed/${encodeURIComponent(id)}`);
  for (const c of (await (await app.api("GET", "/api/comments")).json()) as { id: number; body: string }[]) if (c.body === "Why two?") await app.api("DELETE", `/api/comments/${c.id}`);
  await closeAll();
});

test("marking a file reviewed opens the next one", async ({ app, review: page }) => {
  const current = page.locator(".breadcrumb .crumb.current");
  const tabs = page.locator(".ide-center > .tabs-bar .tab");
  const clear = async () => {
    for (const id of Object.keys((await (await app.api("GET", "/api/reviewed")).json()) as object)) await app.api("DELETE", `/api/reviewed/${encodeURIComponent(id)}`);
  };
  await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
  await expect(current).toContainText("checkout.go");
  await page.locator(".file-reviewed").click();
  await expect(current).toContainText("old.go");
  await expect(tabs.filter({ hasText: "checkout.go" })).toHaveCount(0);
  await page.keyboard.press("Shift+R");
  await expect(current).toContainText("stock.go");
  await page.keyboard.press("Shift+R");
  await expect(current).toContainText("supplier.go");
  await page.keyboard.press("Shift+R");
  await expect(current).toContainText("a_file_with_a_rather_long_name");
  await page.keyboard.press("Shift+R");
  await expect(current).toContainText("handlers.go");

  // Taking a mark back stays in the file, and so does a mark in the list.
  await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
  await page.keyboard.press("Shift+R");
  await expect(page.locator(".file-reviewed")).toHaveText("Mark file reviewed");
  await page.locator(`.tree-file[title="${CHECKOUT}"] .mark`).click();
  await expect(page.locator(".file-reviewed")).toContainText("File reviewed");
  await expect(current).toContainText("checkout.go");

  await page.locator('.tree-file[title="README.md"]').click();
  await page.keyboard.press("Shift+R");
  for (const name of ["handlers.go", "monthly_report.py", "OrdersOfACustomer.tsx"]) {
    await expect(current).toContainText(name);
    await page.keyboard.press("Shift+R");
  }
  await expect(page.locator(".notice")).toHaveText("All files are reviewed");
  await expect(current).toContainText("OrdersOfACustomer.tsx");
  await clear();
});

test("a click on a name shows it everywhere in the file", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const same = page.locator(".cm-same");
  await word(page, "func ValidateAndCalculateTotals", "quantity").click();
  await expect(same).toHaveText(["quantity", "quantity", "quantity", "quantity"]);
  await expect.poll(() => page.locator(".cm-same-marks i").count()).toBeGreaterThan(1);
  await word(page, "const Limit = 20", "Limit").click();
  await expect(same).toHaveText(["Limit", "Limit"]); // not the deleted line, it is other code
  await page.locator(".cm-line", { hasText: "return 0" }).first().click({ position: { x: 400, y: 5 } });
  await expect(same).toHaveCount(0);
});

test("notes of the guide are marked beside the scrollbar", async ({ review: page }) => {
  const hints = [
    { id: "h1", path: CHECKOUT, line: 13, hunkId: "h", kind: "risk", text: "Is it enough?" },
    { id: "h2", path: CHECKOUT, line: 13, hunkId: "h", kind: "question", text: "Why here?" },
  ];
  await page.route("**/api/guide/ask", (r) => (r.request().postDataJSON() as { kind: string }).kind !== "overview" ? r.fallback() : r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders.", hints })}\n\n` }));
  await page.reload();
  await open(page, CHECKOUT);
  await expect(page.locator(".hint-card")).toHaveCount(2);
  const marks = page.locator(".cm-hint-marks i");
  await expect(marks).toHaveCount(1);

  // Scrolled as far as the mark says, the note is on the screen.
  const scroller = page.locator(".diff-host > .cm-editor .cm-scroller");
  const top = await marks.evaluate((m) => parseFloat((m as HTMLElement).style.top));
  // For a few frames after opening, the editor still holds its place.
  await expect(async () => {
    await scroller.evaluate((e, t) => (e.scrollTop = (e.scrollHeight * t) / 100 - 40), top);
    await expect(page.locator(".hint-card").first()).toBeInViewport({ timeout: 300 });
  }).toPass();

  await page.locator(".hint-card").first().getByRole("button", { name: "Dismiss" }).click();
  await expect(marks).toHaveCount(1);
  await page.locator(".hint-card").first().getByRole("button", { name: "Dismiss" }).click();
  await expect(marks).toHaveCount(0);
});

test("holding H squeezes the file to the highlighted name", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const only = page.locator(".only-same");
  const scroller = page.locator(".diff-host > .cm-editor .cm-scroller");
  await page.keyboard.down("h");
  await expect(page.locator(".notice")).toContainText("Click a name first");
  await page.keyboard.up("h");
  await word(page, "const Limit = 20", "Limit").click();
  await expect(page.locator(".cm-same")).toHaveCount(2);
  const before = await scroller.evaluate((e) => e.scrollTop);

  await page.keyboard.down("h");
  await page.keyboard.down("h"); // a held key repeats
  await expect(only).toHaveCount(1);
  await expect(only.locator(".cm-same")).toHaveText(["Limit", "Limit"]);
  await expect(only).toContainText("2 places");
  await expect(only).not.toContainText("func price");
  await expect(only).not.toContainText("@@");
  await expect(page.locator(".pick-bar")).not.toBeVisible();
  await page.keyboard.up("h");
  await expect(only).toHaveCount(0);
  expect(await scroller.evaluate((e) => e.scrollTop)).toBe(before);

  await page.keyboard.down("h");
  await only.locator(".cm-line", { hasText: "quantity > Limit" }).click();
  await page.keyboard.down("h");
  await expect(only).toHaveCount(0); // the click has ended it, the key is still down
  await page.keyboard.up("h");
  await expect(page.locator(".cm-activeLine", { hasText: "quantity > Limit" })).toBeVisible();
});

test("the button of H switches it on and off and is lit meanwhile", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const only = page.locator(".only-same");
  const button = page.getByRole("button", { name: "Only the highlighted name" });
  await page.locator(".cm-line", { hasText: "// Limit is the largest order" }).click(); // no name here
  await expect(page.locator(".cm-same")).toHaveCount(0);
  await button.click();
  await expect(page.locator(".notice")).toContainText("Click a name first");
  await expect(button).toHaveAttribute("aria-pressed", "false");
  await word(page, "const Limit = 20", "Limit").click();
  await expect(page.locator(".cm-same")).toHaveCount(2);

  for (const end of [() => button.click(), () => page.keyboard.press("Escape"), () => page.keyboard.press("h"), () => page.locator(".whole-file").click()]) {
    await button.click();
    await expect(only).toHaveCount(1);
    await expect(button).toHaveAttribute("aria-pressed", "true");
    await end();
    await expect(only).toHaveCount(0);
    await expect(button).toHaveAttribute("aria-pressed", "false");
    await page.waitForTimeout(250);
    await expect(only).toHaveCount(0);
  }
  await page.locator(".whole-file").click(); // the last of them has also switched the view
  await expect(page.locator(".whole-file")).toHaveAttribute("aria-pressed", "false");

  await page.keyboard.down("h");
  await expect(button).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.up("h");
  await expect(button).toHaveAttribute("aria-pressed", "false");

  await button.click();
  await only.locator(".cm-line", { hasText: "quantity > Limit" }).click();
  await expect(only).toHaveCount(0);
  await expect(button).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator(".cm-activeLine", { hasText: "quantity > Limit" })).toBeVisible();
});

test("only a held H squeezes the file, not a tap or the mouse", async ({ review: page }) => {
  await open(page, CHECKOUT);
  // Counts every time the file was squeezed, however short.
  await page.evaluate(() => {
    const w = window as unknown as { squeezed: number };
    w.squeezed = 0;
    new MutationObserver((l) => l.forEach((m) => m.addedNodes.forEach((n) => n instanceof Element && n.matches(".only-same") && w.squeezed++))).observe(document.body, { childList: true, subtree: true });
  });
  const squeezed = () => page.evaluate(() => (window as unknown as { squeezed: number }).squeezed);
  const name = word(page, "const Limit = 20", "Limit");
  await name.click();
  await expect(page.locator(".cm-same")).toHaveCount(2);
  await page.keyboard.press("h");
  await page.waitForTimeout(500);
  expect(await squeezed(), "a click and a tap").toBe(0);

  await name.hover();
  await page.mouse.down();
  await page.waitForTimeout(700);
  await page.mouse.up();
  expect(await squeezed(), "a long press of the mouse").toBe(0);
});

test("holding H finds places the diff does not show", async ({ review: page }) => {
  const path = "internal/domain/stock/stock.go";
  await page.locator(`.tree-file[title="${path}"]`).click();
  await expect(page.locator(".cm-line", { hasText: "func Last" })).toHaveCount(0);
  await word(page, "const Shelves = 9", "Shelves").click();
  await expect(page.locator(".cm-same")).not.toHaveCount(0);
  await page.keyboard.down("h");
  const last = page.locator(".only-same .cm-line", { hasText: "return Shelves - 1" });
  await last.click();
  await page.keyboard.up("h");
  await expect(page.locator(".diff-host > .cm-editor .cm-activeLine", { hasText: "return Shelves - 1" })).toBeVisible();
});

test("the file on screen is found among all files", async ({ review: page }) => {
  const path = "internal/domain/stock/stock.go";
  await page.locator(`.tree-file[title="${path}"]`).click();
  await expect(page.locator(".cm-line", { hasText: "const Shelves = 9" })).toBeVisible();
  const all = page.getByRole("tab", { name: "All files" });
  const row = page.locator(`.file-tree .tree-file[title="${path}"]`);
  await expect(all).toHaveAttribute("aria-selected", "false");
  await page.getByRole("button", { name: "Show in all files" }).click();
  await expect(all).toHaveAttribute("aria-selected", "true");
  await expect(row).toBeInViewport();

  // Also when its folder was closed or scrolled away since.
  await page.locator(".file-tree .tree-dir", { hasText: "stock" }).click();
  await expect(row).toHaveCount(0);
  await page.locator(".cm-line", { hasText: "const Shelves = 9" }).click();
  await page.keyboard.press("Escape");
  await page.keyboard.press("l");
  await expect(row).toBeInViewport();
  await page.getByRole("tab", { name: /^Changed/ }).click();
});

test.describe("the whole file as it is now", () => {
  const STOCK = "internal/domain/stock/stock.go";
  const button = (page: Page) => page.locator(".whole-file");
  const line = (page: Page, text: string) => page.locator(".diff-host > .cm-editor .cm-line", { hasText: text });
  const openStock = async (page: Page) => {
    await page.locator(`.tree-file[title="${STOCK}"]`).click();
    await expect(line(page, "const Shelves = 9")).toBeVisible();
  };
  /** Back to the diff, once that is saved. */
  const asDiff = async (page: Page) => {
    const saved = page.waitForRequest((r) => r.url().endsWith("/api/place") && r.method() !== "GET" && !(r.postDataJSON() as { whole?: string[] }).whole?.length);
    await button(page).click();
    await expect(button(page)).toHaveAttribute("aria-pressed", "false");
    await (await saved).response();
  };

  test("has no deleted lines, marks the new ones, and keeps the place on the way back", async ({ review: page }) => {
    await openStock(page);
    await expect(line(page, "const Shelves = 8")).toHaveCount(1);
    const tab = page.locator(".tab.active", { hasText: "stock.go" });
    await expect(tab).not.toContainText("whole");
    await page.keyboard.press("w");
    await expect(button(page)).toHaveAttribute("aria-pressed", "true");
    await expect(tab).toContainText("whole");
    await expect(line(page, "const Shelves = 8")).toHaveCount(0);
    await expect(page.locator(".cm-l-hunk, .cm-l-del, .cm-l-gap, .ctx-fold")).toHaveCount(0);
    await expect(page.locator(".cm-l-add")).toHaveText([/^const Shelves = 9/]);
    await expect(page.locator(".cm-num-old")).toBeHidden();

    // The diff does not show the end of this file; back there, the line at the cursor is still in sight.
    await page.keyboard.press("Control+End");
    await line(page, "return Shelves - 1").click();
    await page.keyboard.press("Escape");
    await button(page).click();
    await expect(line(page, "const Shelves = 8")).toHaveCount(1);
    await expect(page.locator(".cm-activeLine", { hasText: "return Shelves - 1" })).toBeInViewport();
  });

  test("belongs to one file and is remembered", async ({ review: page }) => {
    await openStock(page);
    await page.keyboard.press("w");
    await expect(button(page)).toHaveAttribute("aria-pressed", "true");
    await open(page, CHECKOUT);
    await expect(button(page)).toHaveAttribute("aria-pressed", "false");
    await openStock(page);
    await expect(button(page)).toHaveAttribute("aria-pressed", "true");
    await page.waitForTimeout(600); // the place is saved shortly after a move
    await page.reload();
    await expect(button(page)).toHaveAttribute("aria-pressed", "true");
    await asDiff(page);
  });

  test("is remembered when the page goes away at once", async ({ review: page }) => {
    await openStock(page);
    await page.waitForTimeout(600); // the place is saved shortly after a move
    await page.keyboard.press("w");
    await expect(button(page)).toHaveAttribute("aria-pressed", "true");
    await page.reload();
    await expect(line(page, "const Shelves = 9")).toBeVisible();
    await expect(button(page)).toHaveAttribute("aria-pressed", "true");
    await asDiff(page);
  });

  test("leads to changes and definitions, and H works in it", async ({ review: page }) => {
    await open(page, CHECKOUT);
    await page.keyboard.press("w");
    await expect(page.locator(".cm-l-del")).toHaveCount(0);
    await expect(page.locator(".ctx-callers").first()).toBeVisible();
    await page.keyboard.press("n");
    await expect(page.locator(".cm-activeLine.cm-l-add")).toHaveCount(1);

    await word(page, "const Limit = 20", "Limit").click();
    await expect(page.locator(".cm-same")).toHaveCount(2);
    await page.keyboard.down("h");
    await expect(page.locator(".only-same .cm-same")).toHaveCount(2);
    await expect(page.locator(".only-same .cm-l-del")).toHaveCount(0);
    await page.keyboard.up("h");

    await word(page, "return quantity * price(ctx)", "price").click();
    await page.keyboard.press("d");
    await expect(page.locator(".cm-activeLine", { hasText: "func price" })).toBeVisible();
    await asDiff(page);
  });

  test("takes comments and marks, and an unfinished comment survives the switch", async ({ app, review: page }) => {
    await openStock(page);
    await page.keyboard.press("w");
    await line(page, "const Shelves = 9").click();
    await page.keyboard.press("Escape");
    await page.keyboard.press("c");
    const box = page.locator(".comment-box textarea");
    await box.fill("Who counts them?");
    await button(page).click();
    await expect(line(page, "const Shelves = 8")).toHaveCount(1);
    await expect(box).toHaveValue("Who counts them?");
    await button(page).click();
    await expect(line(page, "const Shelves = 8")).toHaveCount(0);
    await expect(box).toHaveValue("Who counts them?");
    await box.press("Control+Enter");
    await expect(page.locator(".comment-card", { hasText: "Who counts them?" }).first()).toBeVisible();

    const reviewed = page.locator(".cm-l-add.cm-l-reviewed");
    await line(page, "const Shelves = 9").click();
    await page.keyboard.press("r");
    await expect(reviewed).toHaveCount(1);
    await page.keyboard.press("r");
    await expect(reviewed).toHaveCount(0);

    const all = (await (await app.api("GET", "/api/comments")).json()) as { id: number; path: string; line: number; side: string; body: string }[];
    const mine = all.find((c) => c.body === "Who counts them?")!;
    expect(mine).toMatchObject({ path: STOCK, side: "new", line: 4 });
    await app.api("DELETE", `/api/comments/${mine.id}`);
    await asDiff(page);
  });

  test("gives way to the diff for a comment on a deleted line", async ({ app, review: page }) => {
    await openStock(page);
    await line(page, "const Shelves = 8").click();
    await page.keyboard.press("c");
    const box = page.locator(".comment-box textarea");
    await box.fill("Why not eight?");
    await button(page).click();
    await expect(page.locator(".notice")).toContainText("comment on the deleted line");
    await expect(box).toHaveValue("Why not eight?");
    await box.press("Control+Enter");
    await expect(page.locator(".diff-host .comment-card", { hasText: "Why not eight?" })).toBeVisible();
    await button(page).click();
    await expect(page.locator(".diff-host .comment-card")).toHaveCount(0);

    await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
    await page.locator(".comments-panel .cp-body", { hasText: "Why not eight?" }).click();
    await expect(button(page)).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator(".diff-host .comment-card", { hasText: "Why not eight?" })).toBeVisible();
    const all = (await (await app.api("GET", "/api/comments")).json()) as { id: number; body: string }[];
    await app.api("DELETE", `/api/comments/${all.find((c) => c.body === "Why not eight?")!.id}`);
  });

  test("says why there is nothing to switch", async ({ review: page }) => {
    await page.locator('.tree-file[title$="that_does_not_fit.go"]').click({ force: true });
    await expect(line(page, "const Version = 2")).toBeVisible();
    await expect(button(page)).toHaveAttribute("aria-disabled", "true");
    await button(page).click({ force: true });
    await expect(page.locator(".notice")).toContainText("This file is new");
    await page.locator(".notice").click();
    await page.keyboard.press("w");
    await expect(page.locator(".notice")).toContainText("This file is new");
  });

  test("shows the markers of the change", async ({ app, review: page }) => {
    const real = (await (await app.api("GET", "/api/markers")).json()) as { kinds: { id: string }[] };
    const marker = { id: "m", kind: real.kinds[0].id, path: STOCK, line: 8, hunkId: "", text: "Look at this row", places: [], total: 0 };
    await page.route("**/api/markers", (r) => r.fulfill({ json: { kinds: real.kinds, markers: [marker] } }));
    await page.reload();
    await openStock(page);
    await page.keyboard.press("w");
    await expect(page.locator(".marker-line", { hasText: "Look at this row" })).toBeVisible();
    await asDiff(page);
  });
});

test("code of a library opens read-only and looks different", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const background = () => page.locator(".diff-host .cm-editor").evaluate((e) => getComputedStyle(e).backgroundColor);
  const ours = await background();
  const type = word(page, "func ValidateAndCalculateTotals", "Context");
  await type.hover();
  await expect(page.locator(".symbol-hint")).toContainText("standard library · context");
  await expect(page.locator(".symbol-hint .hint-doc")).toContainText("A Context carries a deadline");
  await type.click({ modifiers: ["ControlOrMeta"] });

  await expect(page.locator(".crumb-path")).toContainText("std/context/context.go");
  await expect(page.locator(".library-note")).toHaveText("standard library");
  await expect(page.locator(".cm-activeLine")).toContainText("type Context interface");
  await expect(page.locator(".ide-center > .tabs-bar .tab.library")).toHaveText(/context\.go/);
  expect(await background()).not.toBe(ours);

  // Nothing to comment on or to mark, and no way further in.
  await page.keyboard.press("c");
  await expect(page.locator(".comment-box")).toHaveCount(0);
  await expect(page.locator(".file-reviewed, .cm-add-comment")).toHaveCount(0);
  await word(page, "Deadline() (deadline", "Time").click({ modifiers: ["ControlOrMeta"] });
  await expect(page.locator(".notice")).toContainText("library code");

  // It is there again after a restart of the page, and the way back leads home.
  await page.waitForTimeout(700);
  await page.reload();
  await expect(page.locator(".cm-activeLine")).toContainText("Deadline() (deadline"); // where the last click was
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page.locator(".crumb-path")).toContainText("checkout.go");
  expect(await background()).toBe(ours);
});

test("comments in the code are quiet until the mouse is on them", async ({ review: page }) => {
  await page.keyboard.press("Control+p");
  await page.keyboard.type("orders/model.go");
  await page.keyboard.press("Enter");
  const comment = page.locator(".cm-line .tok-comment").first();
  const color = () => comment.evaluate((e) => getComputedStyle(e).color);
  await page.mouse.move(5, 5);
  await expect(comment).toContainText("Order is what a customer buys");
  const quiet = await color();
  await comment.hover();
  await expect.poll(color).not.toBe(quiet);
  await page.mouse.move(5, 5);
  await expect.poll(color).toBe(quiet);
});

test("any file of the project can be opened", async ({ review: page }) => {
  await page.keyboard.press("Control+p");
  await page.keyboard.type("runner");
  await page.keyboard.press("Enter");
  await expect(page.locator(".crumb-path")).toContainText("consumergroup/runner.go");
  await page.getByRole("tab", { name: "All files" }).click();
  await expect(page.locator(".unchanged.active")).toBeVisible();
  await page.getByRole("tab", { name: /^Changed/ }).click();
});

test("Shift twice opens the search of files", async ({ review: page }) => {
  const search = page.locator(".qo input");
  await page.keyboard.press("Shift");
  await page.keyboard.press("Shift");
  await expect(search).toBeFocused();
  await page.keyboard.type("runner");
  await page.keyboard.press("Enter");
  await expect(page.locator(".crumb-path")).toContainText("consumergroup/runner.go");

  // Not with a click in between.
  await page.keyboard.press("Shift");
  await page.mouse.click(5, 5);
  await page.keyboard.press("Shift");
  await page.waitForTimeout(100);
  await expect(search).toHaveCount(0);
});

test("a pasted path or link opens the file at its line", async ({ review: page }) => {
  const go = async (text: string) => {
    await page.getByRole("button", { name: "Open a file" }).click();
    await page.locator(".qo input").fill(text);
    await page.keyboard.press("Enter");
    await expect(page.locator(".qo")).toHaveCount(0);
  };
  const line = page.locator(".cm-activeLine");
  const path = page.locator(".crumb-path");

  await go("/home/colleague/work/shop/internal/interface/kafka/consumergroup/runner.go:16");
  await expect(path).toContainText("consumergroup/runner.go");
  await expect(line).toContainText("r.Group.Consume");

  // A line of a changed file that the diff does not show.
  await go("https://github.com/example/shop/blob/feature/checkout-limits/internal/domain/stock/stock.go#L62-L63");
  await expect(path).toContainText("stock/stock.go");
  await expect(line).toContainText("n += 11");

  await go("internal/application/checkout/old.go:4"); // deleted
  await expect(path).toContainText("checkout/old.go");
  await expect(line).toContainText("func RoundToWholeCents");
});

test("the search finds functions and types by their name", async ({ review: page }) => {
  const rows = page.locator(".qo-row");
  await page.getByRole("button", { name: "Open a file" }).click();
  await page.locator(".qo input").fill("validateandcalc");
  await expect(rows.first()).toHaveClass(/qo-symbol/);
  await expect(rows.first()).toContainText("checkout.ValidateAndCalculateTotals");
  await expect(rows.first()).toContainText(/checkout\.go:\d+ ?internal\/application\/checkout/);
  await expect(rows.filter({ hasText: "TestValidateAndCalculateTotalsRejectsTooLargeOrders" })).toHaveClass(/test-code/); // tests after production code
  await page.keyboard.press("Enter");
  await expect(page.locator(".qo")).toHaveCount(0);
  await expect(page.locator(".crumb-path")).toContainText("checkout/checkout.go");
  await expect(page.locator(".cm-activeLine")).toContainText("func ValidateAndCalculateTotals");

  // A method, after its type; a file of the name stays first.
  await page.getByRole("button", { name: "Open a file" }).click();
  await page.locator(".qo input").fill("runner");
  await expect(rows.first()).toContainText("runner.go");
  await expect(rows.filter({ hasText: "Runner.Run" })).toHaveCount(1);
  await page.keyboard.press("Escape");
});

test("links of the guide open files that are not changed", async ({ app, review: page }) => {
  const text = "Read `internal/interface/kafka/consumergroup/runner.go:16`, `model.go:4` and `nowhere/else.go:1`.";
  const { head } = (await (await app.api("GET", "/api/review")).json()) as { head: string };
  await app.api("PUT", "/api/threads/links", { v: 1, id: "links", kind: "question", title: "Where?", head, symbol: "", path: "", line: 0, updatedAt: 1, read: false, closed: false, messages: [{ role: "user", text: "Where?" }, { role: "guide", text }] });
  await page.reload();
  const link = (name: string) => page.locator(".guide-link", { hasText: name }).first();
  const line = page.locator(".cm-activeLine");

  await link("runner.go:16").click();
  await expect(page.locator(".crumb-path")).toContainText("consumergroup/runner.go");
  await expect(line).toContainText("r.Group.Consume");

  await link("model.go:4").click(); // two files have this name
  await expect(page.locator(".usages")).toContainText("internal/domain/orders/model.go");
  await page.keyboard.type("payments");
  await page.keyboard.press("Enter");
  await expect(page.locator(".crumb-path")).toContainText("payments/model.go");
  await expect(line).toContainText("type Payment");

  await link("nowhere/else.go").click();
  await expect(page.locator(".notice")).toHaveText("nowhere/else.go is not in this commit");
  await app.api("DELETE", "/api/threads/links");
});

test("links in hints and comments open files that are not changed", async ({ app, review: page }) => {
  const checkout = "internal/application/checkout/checkout.go";
  const runner = "internal/interface/kafka/consumergroup/runner.go:16";
  const saved = (await (await app.api("POST", "/api/comments", { path: checkout, side: "new", line: 12, hunkId: "h", kind: "remark", body: `Compare ${runner}\nand \`Limit\`` })).json()) as { id: number };
  const hint = { id: "h1", path: checkout, line: 13, hunkId: "h", kind: "risk", text: `Not the way of \`${runner}\`` };
  await page.route("**/api/guide/ask", (r) => (r.request().postDataJSON() as { kind: string }).kind !== "overview" ? r.fallback() : r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders.", hints: [hint] })}\n\n` }));
  await page.route("**/api/comments", async (r) => {
    if (r.request().method() !== "GET") return r.fallback();
    const list = (await (await r.fetch()).json()) as { id: number }[];
    await r.fulfill({ json: list.map((c) => (c.id === saved.id ? { ...c, headSha: "before", check: { status: "fixed", by: "guide", reason: `See ${runner}` } } : c)) });
  });
  await page.reload();
  const opens = async (where: string) => {
    await page.locator(`.tree-file[title="${checkout}"]`).click();
    await expect(page.locator(".crumb-path")).toContainText("checkout.go");
    await page.locator(`${where} .guide-link`, { hasText: "runner.go:16" }).click();
    await expect(page.locator(".crumb-path"), where).toContainText("consumergroup/runner.go");
    await expect(page.locator(".cm-activeLine"), where).toContainText("r.Group.Consume");
  };
  await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
  for (const where of [".hint-card", ".comment-card", ".cp-check", ".cp-body"]) await opens(where);

  // The rest of a row still leads to the comment.
  await page.locator(".cp-line").first().click();
  await expect(page.locator(".crumb-path")).toContainText("checkout.go");
  await expect(page.locator(".comment-card .guide-name")).toHaveText("Limit");
  await app.api("DELETE", `/api/comments/${saved.id}`);
});

test("routes are marked in the code", async ({ review: page }) => {
  await page.keyboard.press("Control+p");
  await page.keyboard.type("main.go");
  await page.keyboard.press("Enter");
  const marks = page.locator(".cm-route-mark");
  await expect(marks.nth(4)).toBeVisible(); // the editor draws only the lines in view
  await expect(marks.first()).toHaveText("httproute"); // the line has the path itself
  await marks.nth(1).click();
  await expect(page.locator(".route-row.active .route-path")).toContainText("/payments/{id}/actions");
  await page.locator('.tree-file[title="internal/interface/http/handlers/handlers.go"]').click();
  await expect(marks.first()).toContainText("POST /api/v1/organizations/{organization}/");
});

test("R works in a file that was only opened", async ({ app, review: page }) => {
  const reviewed = async () => Object.keys((await (await app.api("GET", "/api/reviewed")).json()) as object).length;
  // At an unchanged line, where a route or a link leads.
  await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
  await app.api("POST", "/api/comments", { path: "internal/application/checkout/checkout.go", side: "new", line: 19, hunkId: "", kind: "note", body: "Price" });
  await page.reload();
  await page.locator(".cp-row", { hasText: "Price" }).click();
  await expect(page.locator(".cm-activeLine")).toContainText("func price");
  await page.keyboard.press("r");
  await expect.poll(reviewed).toBe(1);
  await page.keyboard.press("r");
  await expect.poll(reviewed).toBe(0);

  // After writing somewhere else, a click on the tab is enough.
  await page.locator(".route-search").click();
  await page.locator(".tab", { hasText: "checkout.go" }).first().click();
  await page.keyboard.press("r");
  await expect.poll(reviewed).toBe(1);
  await page.keyboard.press("r");
  await expect.poll(reviewed).toBe(0);
  for (const c of (await (await app.api("GET", "/api/comments")).json()) as { id: number; body: string }[]) if (c.body === "Price") await app.api("DELETE", `/api/comments/${c.id}`);
});

test("a window keeps the keys when a file arrives behind it", async ({ review: page }) => {
  let release = () => {};
  const held = new Promise<void>((ok) => (release = ok));
  await page.route("**/api/diff/**", async (r) => {
    await held;
    await r.fallback();
  });
  await page.reload();
  await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
  await page.keyboard.press("F1");
  await expect(page.locator(".key-help")).toBeVisible();
  release();
  await page.locator(".ctx-callers").first().waitFor();
  await page.keyboard.press("Escape");
  await expect(page.locator(".key-help")).toHaveCount(0);
});

test("F12 never reaches the browser", async ({ review: page }) => {
  await page.evaluate(() => {
    const w = window as unknown as { left: string[] };
    w.left = [];
    window.addEventListener("keydown", (e) => queueMicrotask(() => e.defaultPrevented || w.left.push(e.key)), true);
  });
  for (const key of ["F12", "F7", "Control+b", "Alt+ArrowLeft"]) await page.keyboard.press(key);
  expect(await page.evaluate(() => (window as unknown as { left: string[] }).left.filter((k) => !["Control", "Alt"].includes(k)))).toEqual([]);
});

test("back leads from the flow to the code one came from", async ({ review: page }) => {
  await open(page, CHECKOUT);
  const large = page.locator(".flow-over");
  for (const leave of ["Alt+ArrowLeft", "Escape"]) {
    await word(page, "const Limit = 20", "Limit").click();
    await page.locator(".cm-line", { hasText: "const Limit = 20" }).locator(".cm-flow-mark").click();
    await expect(large).toBeVisible();
    await page.keyboard.press(leave);
    await expect(large, leave).toHaveCount(0);
    await expect(page.locator(".crumb-path")).toContainText("checkout.go");
    await expect(page.locator(".cm-content")).toBeFocused();
    await expect(page.locator(".cm-activeLine")).toContainText("const Limit = 20");
  }
  // One level of the path at a time: first out of the flow, then up.
  await word(page, "if quantity > Limit", "Limit").click({ modifiers: ["ControlOrMeta"] });
  await expect(page.locator(".crumb")).toHaveCount(2);
  await page.keyboard.press("f");
  await expect(large).toBeVisible();
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(large).toHaveCount(0);
  await expect(page.locator(".crumb")).toHaveCount(2);
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page.locator(".crumb")).toHaveCount(1);
});

test("a wide route goes from left to right and begins at its entry point", async ({ review: page }) => {
  await page.route("**/api/routes", async (r) => {
    const response = await r.fetch();
    const tree = await response.json();
    const root = tree.routes?.[0]?.root;
    if (!root?.children?.length) return r.fulfill({ response });
    const leaf = root.children[0];
    const call = (name: string, children: unknown[] = []) => ({ ...leaf, children, symbol: { ...leaf.symbol, id: name, name }, when: name.endsWith("3") ? "if err != nil" : "" });
    root.children = Array.from({ length: 24 }, (_, i) => call(`step${i}`, i % 6 ? [] : Array.from({ length: 7 }, (_, k) => call(`part${i}of${k}`))));
    tree.routes = [tree.routes[0]];
    return r.fulfill({ json: tree });
  });
  await page.reload();
  await page.locator('.tree-file[title="README.md"]').click(); // not on a way to the change
  await expect(page.locator(".crumb-path")).toContainText("README.md");
  await page.keyboard.press("f");
  const nodes = page.locator(".flow.large .flow-node");
  await expect(nodes).toHaveCount(53);
  await expect(nodes.first()).toBeInViewport({ ratio: 1 });
  const root = (await nodes.first().boundingBox())!;
  const step = (await nodes.nth(1).boundingBox())!;
  expect(step.x).toBeGreaterThan(root.x + root.width + 100);
  await page.screenshot({ path: "e2e/out/wide-flow.png" });
});

test("dragging the flow past its edge moves the flow and nothing else", async ({ review: page }) => {
  await open(page, CHECKOUT);
  await word(page, "func ValidateAndCalculateTotals", "ValidateAndCalculateTotals").click();
  await page.keyboard.press("f");
  const box = page.locator(".flow.large .flow-box");
  const larger = page.getByRole("button", { name: "Larger" });
  for (let i = 0; i < 6; i++) await larger.click();
  const at = () => box.evaluate((b) => [b.scrollLeft, b.scrollTop]);
  const selected = () => page.evaluate(() => String(getSelection()));
  const b = (await box.boundingBox())!;
  const [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
  await box.evaluate((e) => e.scrollTo(150, 150));

  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 40, y + 40, { steps: 4 });
  const inside = await at();
  await page.mouse.move(5, 300, { steps: 10 }); // over the routes
  await page.mouse.move(700, 2, { steps: 10 }); // over the header
  expect(await selected()).toBe("");
  await page.mouse.move(x + 60, y + 60, { steps: 5 });
  expect(await at(), "still follows after it has come back").not.toEqual(inside);
  await page.mouse.move(b.x + b.width + 60, y, { steps: 5 });
  await page.mouse.up(); // over the guide
  const left = await at();
  await page.mouse.move(x, y - 80, { steps: 5 });
  expect(await at(), "ends with the button").toEqual(left);
  expect(await selected()).toBe("");
  await expect(box).toBeVisible(); // no box was clicked

  await box.evaluate((e) => e.scrollTo(0, 0));
  const name = (await page.locator(".flow.large .flow-node text").first().boundingBox())!; // by the text of a box
  await page.mouse.move(name.x + 4, name.y + 6);
  await page.mouse.down();
  await page.mouse.move(name.x + 90, name.y + 60, { steps: 6 });
  expect(await selected()).toBe("");
  await page.mouse.up();
  await expect(box).toBeVisible();

  await page.locator(".flow.large .flow-node").first().click(); // a click still opens the code
  await expect(box).toHaveCount(0);
});

test("a closer look is taken only on request and marks its notes", async ({ app, review: page }) => {
  const path = "internal/application/checkout/checkout.go";
  const asked: string[] = [];
  await page.route("**/api/guide/ask", async (r) => {
    const q = r.request().postDataJSON() as { kind: string; look?: string; cachedOnly?: boolean };
    if (q.kind !== "look") return r.fallback();
    if (!q.cachedOnly) asked.push(q.look!);
    const hints = [{ id: "l1", path, line: 13, hunkId: "h", kind: "risk", text: "Two at once" }];
    await r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify(q.cachedOnly ? { kind: "none" } : { kind: "done", text: "One problem.", hints })}\n\n` });
  });
  await page.reload();
  const row = page.locator(".look", { hasText: "Concurrency" });
  await expect(row.getByRole("button", { name: "Look", exact: true })).toBeEnabled();
  expect(asked).toEqual([]);
  await row.getByRole("button", { name: "Look", exact: true }).click();
  await expect(row.locator(".look-state")).toHaveText("1 note");
  expect(asked).toEqual(["concurrency"]);
  await row.locator(".guide-hints button").click();
  await expect(page.locator(".hint-card")).toContainText("Concurrency");
  await page.locator(".hint-card").getByRole("button", { name: "Dismiss" }).click();
  await expect(row.locator(".look-state")).toHaveText("dealt with");

  await page.getByRole("button", { name: "+ Add your own" }).click();
  await page.locator(".look-name").fill("Money");
  await page.locator(".task-text").fill("Only whole cents.");
  await page.getByRole("button", { name: "Save" }).click();
  const own = page.locator(".look", { hasText: "Money" });
  await expect(page.locator(".look-icon")).toHaveCount(6);
  const drawings = await page.locator(".look-icon path").evaluateAll((all) => all.map((p) => p.getAttribute("d")));
  expect(new Set(drawings).size, "every look has its own sign").toBe(6);
  await own.getByRole("button", { name: "Edit" }).click();
  await page.getByRole("button", { name: "Delete" }).click();
  await expect(own).toHaveCount(0);
  await expect(page.locator(".look")).toHaveCount(5);
  expect(await (await app.api("GET", "/api/looks")).json()).toHaveLength(5);
});

test("a dismissed note goes into a list and can be brought back", async ({ app, review: page }) => {
  const hint = { id: "d1", path: CHECKOUT, line: 13, hunkId: "h", kind: "security", text: "Anyone can ask for a negative quantity." };
  let done: string | undefined;
  await page.route("**/api/guide/ask", (r) => (r.request().postDataJSON() as { kind: string }).kind !== "overview" ? r.fallback() : r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders.", hints: [{ ...hint, done }] })}\n\n` }));
  await page.reload();
  await open(page, CHECKOUT);
  const saved = page.waitForResponse("**/api/hints/done");
  await page.locator(".hint-card").getByRole("button", { name: "Dismiss" }).click();
  expect((await saved).status()).toBe(204);
  await expect(page.locator(".hint-card")).toHaveCount(0);
  done = "dismissed"; // as the server says it from now on
  await page.reload();
  const list = page.locator(".dismissed");
  await list.getByRole("button", { name: "Dismissed (1)" }).click();
  await expect(page.locator(".hint-card")).toHaveCount(0);
  await list.getByRole("button", { name: "Bring back" }).click();
  await expect(page.locator(".hint-card")).toHaveCount(1);
  await expect(list).toHaveCount(0);
  expect((await app.api("PUT", "/api/hints/done", { hint, done: "" })).status).toBe(204);
});

test("a new release is installed on request and the page goes on with it", async ({ review: page }) => {
  let state = { version: "dev", latest: "v9.0.0", stage: "", percent: 0 };
  let asked = 0;
  await page.route("**/api/update", (r) => {
    if (r.request().method() === "GET") return r.fulfill({ json: state });
    asked++;
    state = { ...state, stage: "installing", percent: 40 };
    return r.fulfill({ status: 202, body: "" });
  });
  await page.reload();
  const bar = page.locator(".update");
  await expect(bar).toContainText("rabbithole v9.0.0 is out");
  await bar.getByRole("button", { name: "Update" }).click();
  await expect(bar).toContainText("Downloading v9.0.0: 40%");
  // It fills up like the pill of the indexing.
  await expect
    .poll(() => bar.evaluate((e) => Math.round((100 * (e.querySelector(".indexing-bar")?.getBoundingClientRect().width ?? 0)) / e.clientWidth)))
    .toBe(40);
  expect(asked).toBe(1);
  await page.evaluate(() => Object.assign(window, { old: true }));
  state = { version: "v9.0.0", latest: "", stage: "", percent: 0 };
  await page.waitForFunction(() => !("old" in window)); // loaded again by itself
  state = { version: "dev", latest: "v9.0.0", stage: "", percent: 0 };
  await page.reload();
  await bar.getByRole("button", { name: "Later" }).click();
  await expect(bar).toHaveCount(0);
  await page.reload();
  await page.locator(".route-row").first().waitFor();
  await expect(bar).toHaveCount(0);
});

test("the button next to the version checks for a newer release at once", async ({ review: page }) => {
  // A release build: the button is there only for a version that has releases.
  await page.route("**/api/review", async (r) => r.fulfill({ json: { ...(await (await r.fetch()).json()), version: "v9.0.0" } }));
  let latest = "";
  let fail = false;
  let checks = 0;
  await page.route("**/api/update*", (r) => {
    const now = new URL(r.request().url()).searchParams.get("check") === "now";
    if (now) checks++;
    if (now && fail) return r.fulfill({ status: 502, body: "could not ask GitHub: no network" });
    return r.fulfill({ json: { version: "v9.0.0", latest: now ? latest : "", stage: "", percent: 0 } });
  });
  await page.reload();
  const check = page.getByRole("button", { name: "Check for a newer version" });
  const bar = page.locator(".update");
  await check.click();
  await expect(bar).toContainText("rabbithole v9.0.0 is the latest version");
  fail = true;
  await check.click();
  await expect(bar).toContainText("Not checked: could not ask GitHub: no network");
  fail = false;
  latest = "v9.1.0";
  await check.click();
  await expect(bar).toContainText("rabbithole v9.1.0 is out");
  await expect(bar.getByRole("button", { name: "Update" })).toBeVisible();
  expect(checks).toBe(3);
});

test("after new commits the guide checks open comments by itself, once", async ({ app, review: page }) => {
  const saved = (await (await app.api("POST", "/api/comments", { path: CHECKOUT, side: "new", line: 13, hunkId: "h", kind: "blocker", body: "Negative orders pass." })).json()) as { id: number };
  let asked = 0;
  let check: object | null = null;
  const old = async () => ((await (await app.api("GET", "/api/comments")).json()) as { id: number; settled: boolean }[]).map((c) => (c.id === saved.id ? { ...c, headSha: "earlier", check: c.settled ? null : check } : c));
  await page.route("**/api/comments", async (r) => r.fulfill({ json: await old() }));
  await page.route("**/api/comments/check", async (r) => {
    asked++;
    check = { status: "fixed", reason: `${CHECKOUT}:14 refuses them`, by: "guide" };
    await r.fulfill({ json: { comments: await old() } });
  });
  await page.route("**/api/guide/ask", (r) => r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders." })}\n\n` }));
  await page.reload();
  const tab = page.locator(".bottom-tabs .tab", { hasText: "Comments" });
  await expect(tab).toContainText("1 to confirm");
  await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
  await expect(page.locator(".report-note", { hasText: "dealt with" })).toBeVisible();
  await page.getByRole("button", { name: "Look and settle" }).click();
  await expect(page.locator(".to-confirm")).toContainText("Fixed");
  // It can be settled where the code is, too.
  await open(page, CHECKOUT);
  const card = page.locator(".comment-card", { hasText: "Negative orders pass." });
  await card.hover();
  await card.getByRole("button", { name: "Settle" }).click();
  await expect(card).toHaveCount(0);
  await expect(tab).not.toContainText("to confirm");
  expect(asked).toBe(1);
  await app.api("DELETE", `/api/comments/${saved.id}`);
});

test("markers point to what is easily overlooked", async ({ review: page }) => {
  const SUPPLIER = "internal/domain/stock/supplier.go";
  const tab = page.locator(".bottom-tabs .tab", { hasText: "Markers" });
  await expect(tab).toHaveText("Markers (3)");
  // The header, the tree and the scrollbar say it too: the tab alone is easily missed.
  await expect(page.locator(`.tree-file[title="${SUPPLIER}"] .flagged`)).toHaveText("⚑3");
  await page.locator(".marker-count", { hasText: "3 markers" }).click();
  await expect(tab).toHaveClass(/active/);
  const row = (text: string) => page.locator(".ide-bottom .marker-row", { hasText: text });
  await row("never closed").click();
  await expect(page.locator(`.tab.active[title^="${SUPPLIER}"]`)).toBeVisible();
  const inCode = page.locator(".cm-content .marker-line");
  await expect(inCode).toHaveCount(3);
  await expect(inCode.filter({ hasText: "Resources" })).toContainText("resp.Body is never closed");
  await expect(inCode.filter({ hasText: "Nothing uses Ordered" })).toBeVisible();

  // A kind that is off leaves the code and the count at once, in all reviews.
  const kind = page.locator(".marker-kinds button", { hasText: "Resources" });
  await kind.click();
  await expect(inCode).toHaveCount(2);
  await expect(tab).toHaveText("Markers (2)");
  await page.reload();
  await expect(tab).toHaveText("Markers (2)");
  await tab.click();
  await kind.click();
  await expect(tab).toHaveText("Markers (3)");

  await row("strconv.Atoi").click(); // opens the file again
  await expect(inCode).toHaveCount(3);

  // A dismissed one stays away after the page is loaded again, and can come back.
  await row("strconv.Atoi").getByRole("button", { name: "Dismiss" }).click();
  await expect(inCode).toHaveCount(2);
  await page.reload();
  await expect(tab).toHaveText("Markers (2)");
  await tab.click();
  await page.locator(".ide-bottom").getByRole("button", { name: "Dismissed (1)" }).click();
  await row("strconv.Atoi").getByRole("button", { name: "Bring back" }).click();
  await expect(tab).toHaveText("Markers (3)");
});

test("a marker becomes a comment or a question", async ({ app, review: page }) => {
  let asked: { kind: string; line?: number; fragment?: { text: string }; messages?: { text: string }[] } | null = null;
  await page.route("**/api/guide/ask", (r) => {
    const q = r.request().postDataJSON() as NonNullable<typeof asked>;
    if (q.kind === "chat") asked = q;
    return r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: q.kind === "chat" ? "Yes, close it." : "It asks a supplier." })}\n\n` });
  });
  await page.reload();
  await page.locator('.tree-file[title="internal/domain/stock/supplier.go"]').click();
  const marker = page.locator(".cm-content .marker-line", { hasText: "never closed" });
  await marker.getByRole("button", { name: "Ask" }).click();
  await expect(page.locator(".ide-right")).toContainText("Yes, close it.");
  expect(asked!.fragment?.text).toBe("resp, err := supplier.Get(address)");
  expect(asked!.messages?.at(-1)?.text).toContain("resp.Body is never closed");

  await marker.getByRole("button", { name: "Comment" }).click();
  await page.locator(".cm-content .comment-box").getByRole("button", { name: "Save" }).click();
  await expect(marker).toHaveCount(0);
  const comments = (await (await app.api("GET", "/api/comments")).json()) as { id: number; path: string; body: string; line: number }[];
  const mine = comments.find((c) => c.path.endsWith("supplier.go"));
  expect(mine).toMatchObject({ line: 14, body: expect.stringContaining("never closed") as string });
  await app.api("DELETE", `/api/comments/${mine!.id}`);
  for (const t of (await (await app.api("GET", "/api/threads")).json()) as { id: string }[]) await app.api("DELETE", `/api/threads/${t.id}`);
});

test("the start page leads into the change", async ({ app, review: page }) => {
  const clear = async () => {
    for (const id of Object.keys((await (await app.api("GET", "/api/reviewed")).json()) as object)) await app.api("DELETE", `/api/reviewed/${encodeURIComponent(id)}`);
  };
  await clear();
  await page.route("**/api/place", (r) => (r.request().method() === "GET" ? r.fulfill({ json: null }) : r.fulfill({ status: 204 })));
  await page.route("**/api/companions", (r) => r.fulfill({ json: [{ path: "internal/domain/orders/model.go", with: CHECKOUT, together: 8, of: 10 }] }));
  await page.reload();
  const start = page.locator(".start-page");
  const total = start.locator(".start-head .ctx-dim");
  await expect(total).toContainText(/^0 of \d+ read/);
  await expect(start.locator(".start-row", { hasText: "stock.Ordered" })).toContainText("⚑");

  // A function is opened with the way down to it from its entry point.
  await start.getByRole("button", { name: /^Show all/ }).click();
  await start.locator(".start-row", { hasText: "checkout.ValidateAndCalculateTotals" }).click();
  await expect(page.locator(".breadcrumb .crumb.current")).toContainText("checkout.ValidateAndCalculateTotals");
  await expect(page.locator(".breadcrumb .crumb").first()).toContainText("POST /api/v1");

  // The list stays at hand, and goes on with what is left.
  await page.locator(".bottom-tabs .tab", { hasText: "Start here" }).click();
  const panel = page.locator(".ide-bottom .start");
  const next = panel.locator(".start-next");
  const first = (await next.textContent())!;
  await next.click();
  await page.keyboard.press("Shift+R");
  await expect(next).not.toHaveText(first);
  await expect(next).toContainText("Go on with");

  await panel.locator(".start-row", { hasText: "internal/domain/orders/model.go" }).click();
  await expect(page.locator(".breadcrumb .crumb.current")).toContainText("model.go");
  await clear();
});

test("one key leads through the whole change", async ({ app, review: page }) => {
  for (const id of Object.keys((await (await app.api("GET", "/api/reviewed")).json()) as object)) await app.api("DELETE", `/api/reviewed/${encodeURIComponent(id)}`);
  await page.route("**/api/place", (r) => (r.request().method() === "GET" ? r.fulfill({ json: null }) : r.fulfill({ status: 204 })));
  await page.reload();
  await page.locator(".start-page .start-row").first().waitFor();

  // From a handler the next step is what it calls.
  await page.keyboard.press("s");
  await page.keyboard.type("refunds");
  await page.keyboard.press("Enter");
  const go = page.locator(".next-go");
  const left = page.locator(".next-left");
  await expect(go).toHaveText("Next: ValidateAndCalculateTotals");
  await expect(go).toHaveAttribute("title", /is changed and is called here, line \d+/);
  await expect(left).toHaveText(/^\d+ left/);

  // The list opens on request, says why, and closes without leaving the place.
  await left.click();
  const menu = page.locator(".next-menu");
  await expect(menu).toContainText("Called from RefundsWithAVeryDescriptiveName");
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  await expect(page.locator(".breadcrumb .crumb.current")).toContainText("POST /api/v1");
  await left.click();
  await menu.getByRole("menuitem", { name: /^ValidateAndCalculateTotals/ }).click();
  await expect(menu).toHaveCount(0);
  await expect(page.locator(".breadcrumb .crumb.current")).toContainText("checkout.ValidateAndCalculateTotals");

  // What is left is named beside the report.
  await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
  await expect(page.locator(".never-opened")).toContainText("stock.Ordered");

  await expect(go).not.toHaveText("Next: ValidateAndCalculateTotals");
  const been = new Set<string>();
  let n = Number((await left.textContent())!.split(" ")[0]);
  const all = n;
  while (n > 0) {
    await page.keyboard.press("g");
    n--;
    if (n > 0) await expect(left).toHaveText(new RegExp(`^${n} left`));
    been.add((await page.locator(".breadcrumb .crumb.current").textContent())!);
  }
  expect(been.size).toBe(all);
  await expect(page.locator(".next-done")).toBeVisible();
  await expect(page.locator(".never-opened")).toHaveCount(0);
  await page.keyboard.press("g");
  await expect(page.locator(".notice")).toContainText("Every changed function was opened");
});

test("entry points that do something else lead to the place", async ({ app, review: page }) => {
  // Both versions were analyzed; here the handlers only pass on another number.
  await expect(page.locator(".bottom-tabs .tab", { hasText: "Behavior" })).toHaveText("Behavior (0)");

  const tree = (await (await app.api("GET", "/api/routes")).json()) as { routes: { entry: { label: string; kind: string } }[] };
  const posts = tree.routes.filter((r) => r.entry.kind === "http");
  const at = { id: "example.com/shop/internal/application/checkout.ValidateAndCalculateTotals", name: "ValidateAndCalculateTotals", pkg: "example.com/shop/internal/application/checkout", signature: "", kind: "func", loc: { path: CHECKOUT, line: 9, col: 6, startLine: 8, endLine: 17 } };
  const gained = [{ kind: "database", text: "writes refunds", at, line: 11 }];
  const routes = [...posts.map((r) => ({ entry: r.entry, status: "changed", gained, lost: [{ kind: "message", text: "sends messages to orders.created", at, line: 3 }] })), { entry: { ...posts[0].entry, label: "GET /old" }, status: "gone", gained: [], lost: [] }];
  await page.route("**/api/behavior", (r) => r.fulfill({ json: { routes, partial: false, compared: true } }));
  await page.route("**/api/place", (r) => (r.request().method() === "GET" ? r.fulfill({ json: null }) : r.fulfill({ status: 204 })));
  await page.reload();
  await page.locator(".start-page .start-behavior").click();
  const panel = page.locator(".ide-bottom .behavior");
  await expect(panel.locator(".behavior-group")).toHaveCount(2); // one difference is told once
  await panel.getByRole("button", { name: /^\+\d+ with the same difference/ }).click();
  await expect(panel.locator("button.behavior-route")).toHaveCount(posts.length);
  await panel.locator(".effect.gained a").click();
  await expect(page.locator(".breadcrumb .crumb").first()).toContainText("POST /api/v1");
  await expect(page.locator(".breadcrumb .crumb.current")).toContainText("checkout.ValidateAndCalculateTotals");
});

test("a rule of the team is added, checks the change, and goes", async ({ review: page }) => {
  await page.locator(".bottom-tabs .tab", { hasText: "Markers" }).click();
  await page.getByRole("button", { name: "Rules of your own…" }).click();
  const window = page.getByRole("dialog", { name: "Rules of your own" });
  await expect(window).toContainText("There are no rules yet");
  await window.getByRole("button", { name: "Add a rule from code…" }).click();
  await window.locator("textarea").fill("export function info( {");
  await window.getByRole("button", { name: "Save" }).click();
  await expect(window.locator(".comment-err")).toContainText("cannot be used");
  await window.locator("textarea").fill(`export const info = () => ({ name: "Timeouts", description: "Timeouts are named constants." });
export const check = ({ functions }) => functions.flatMap((f) => f.uses.filter((u) => u.pkg === "strconv" && u.name === "Atoi").map((u) => ({ path: f.path, line: u.line, text: f.name + " parses a number by hand" })));`);
  await window.getByRole("button", { name: "Save" }).click();
  await expect(window.locator("h3")).toHaveText("Timeouts");
  await page.keyboard.press("Escape");
  await expect(window).toHaveCount(0);

  const kind = page.locator(".marker-kinds button", { hasText: "Timeouts" });
  await expect(kind).toHaveText("Timeouts 1");
  await page.locator(".ide-bottom .marker-row", { hasText: "Ordered parses a number by hand" }).click();
  await expect(page.locator(".cm-content .marker-line", { hasText: "parses a number by hand" })).toBeVisible();
  await kind.click();
  await expect(page.locator(".ide-bottom .marker-row", { hasText: "parses a number by hand" })).toHaveCount(0);
  await kind.click();

  await page.getByRole("button", { name: "Rules of your own…" }).click();
  await window.getByRole("button", { name: "Delete…" }).click();
  await window.getByRole("button", { name: "Delete for all reviews" }).click();
  await expect(window).toContainText("There are no rules yet");
  await page.keyboard.press("Escape");
  await expect(kind).toHaveCount(0);
});

test("discussions of the merge request are folded under their lines and listed in the panel", async ({ review: page }) => {
  const note = (author: string, body: string) => ({ author, body, createdAt: "2026-12-15T09:30:00Z", link: "https://gitlab.example.com/x#note_1" });
  const on = (id: string, line: number, o: object, ...notes: object[]) => ({ id, path: CHECKOUT, side: "new", line, outdated: false, resolved: false, notes, ...o });
  let problem = "";
  let list = [
    on("general", 0, { path: "" }, note("Ann", "Nice work")),
    on("open", 13, {}, note("Ann", "<!-- x -->Why `Limit`? <img src=x onerror=alert(1)>"), note("Bob", "Agreed with sales")),
    on("done", 14, { resolved: true }, note("Ann", "Typo")),
    on("lost", 0, { outdated: true }, note("Bob", "Where is the test?")),
  ];
  await page.route("**/api/review", async (r) => r.fulfill({ json: { ...((await (await r.fetch()).json()) as object), service: "GitHub" } }));
  await page.route("**/api/discussions", (r) => r.fulfill({ json: problem ? { discussions: [], problem } : { discussions: list } }));
  await page.reload();
  await open(page, CHECKOUT);

  const card = page.locator(".cm-comment-widget .talk-card");
  await expect(card).toHaveCount(1);
  await expect(card).toContainText("Why `Limit`?");
  await expect(card).toContainText("1 reply");
  await expect(card.locator(".talk-source")).toHaveText("GitHub");
  await expect(card).not.toContainText("sales");
  await card.locator(".talk-line").click();
  await expect(card).toContainText("Agreed with sales");
  await expect(card.locator("img")).toHaveCount(0);
  await expect(card.getByRole("link").first()).toHaveAttribute("href", "https://gitlab.example.com/x#note_1");

  const tab = page.locator(".bottom-tabs .tab", { hasText: "Comments" });
  await expect(tab).toContainText(/\(\d+ \+ 3\)/);
  await tab.click();
  const panel = page.locator(".talks");
  await expect(panel.locator(".talk-card")).toHaveCount(3);
  await expect(panel).toContainText("Where is the test?");
  await panel.getByRole("button", { name: /Resolved \(1\)/ }).click();
  await expect(panel).toContainText("Typo");

  // From another file back to the line; what was unfolded stays so.
  await page.locator('.tree-file[title="README.md"]').click();
  await expect(card).toHaveCount(0);
  await panel.getByTitle("Show the line").first().click();
  await expect(card).toContainText("Agreed with sales");

  // A failure keeps what is known; the next answer replaces it.
  problem = "no access";
  await panel.getByRole("button", { name: "Refresh" }).click();
  await expect(panel).toContainText("could not be read: no access");
  await expect(card).toHaveCount(1);
  problem = "";
  list = list.slice(0, 1);
  await panel.getByRole("button", { name: "Refresh" }).click();
  await expect(card).toHaveCount(0);
  await expect(tab).toContainText(/\(\d+ \+ 1\)/);
});

test("a review without a merge request says nothing about discussions", async ({ review: page }) => {
  await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
  await expect(page.locator(".comments-panel, .bottom-body .empty").first()).toBeVisible();
  await expect(page.locator(".talks")).toHaveCount(0);
});

test("comments are sent to the merge request only after they were chosen and confirmed", async ({ app, review: page }) => {
  const ids: number[] = [];
  for (const [line, kind, body] of [[12, "blocker", "First"], [13, "remark", "Second"], [14, "note", "For me"]] as const)
    ids.push(((await (await app.api("POST", "/api/comments", { path: CHECKOUT, side: "new", line, hunkId: "h", kind, body })).json()) as { id: number }).id);
  type Out = { id: number; body: string };
  const posts: Out[][] = [];
  const links = new Map<number, string>();
  let refuse = ids[1];
  await page.route("**/api/discussions", (r) => r.fulfill({ json: { discussions: [] } }));
  await page.route("**/api/comments", async (r) => {
    const all = (await (await app.api("GET", "/api/comments")).json()) as { id: number }[];
    await r.fulfill({ json: all.filter((c) => ids.includes(c.id)).map((c) => (links.has(c.id) ? { ...c, sent: { link: links.get(c.id), changed: false } } : c)) });
  });
  await page.route("**/api/send*", (r) => {
    if (r.request().method() === "GET") return r.fulfill({ json: ids.map((id, i) => ({ id, general: i === 1, body: `text ${i}` })) });
    const { comments } = r.request().postDataJSON() as { comments: Out[] };
    posts.push(comments);
    return r.fulfill({
      json: comments.map(({ id }) => {
        if (id === refuse) return { id, error: "not accepted" };
        links.set(id, `https://gitlab.example.com/x#note_${id}`);
        return { id, link: links.get(id) };
      }),
    });
  });
  await page.reload();
  await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
  await page.getByRole("button", { name: /^Send to/ }).click();
  const win = page.getByRole("dialog", { name: /^Send comments/ });
  const boxes = win.getByRole("checkbox");
  await expect(boxes).toHaveCount(3);
  await expect(boxes.nth(2)).not.toBeChecked(); // a note may be for the reviewer only
  await expect(win).toContainText("as a general comment");
  await page.keyboard.press("w"); // no key reaches the review behind
  await expect(page.locator(".whole-file[aria-pressed=true]")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(win).toHaveCount(0);
  expect(posts).toEqual([]);

  await page.getByRole("button", { name: /^Send to/ }).click();
  await win.getByRole("button", { name: "Send 2 comments" }).click();
  await expect(win).toContainText("1 comment sent, 1 not");
  await expect(win).toContainText("not accepted");
  await expect(boxes.first()).toBeDisabled();
  expect(posts).toEqual([[expect.objectContaining({ id: ids[0], body: "text 0" }), expect.objectContaining({ id: ids[1], body: "text 1" })]]);

  refuse = 0;
  await win.getByRole("button", { name: "Send 1 comment" }).click();
  await expect(win.getByRole("link", { name: "✓ Sent" })).toHaveCount(2);
  expect(posts[1].map((c) => c.id)).toEqual([ids[1]]);
  await win.getByRole("button", { name: "Close" }).click();

  await page.getByRole("button", { name: /^Send to/ }).click(); // later on nothing goes twice
  await expect(win.getByRole("button", { name: "Send 0 comments" })).toBeDisabled();
  await page.keyboard.press("Escape");
  for (const id of ids) await app.api("DELETE", `/api/comments/${id}`);
});

test("a comment that was edited after it was sent is updated there, after both texts were seen", async ({ app, review: page }) => {
  const link = "https://gitlab.example.com/x#note_1";
  const made: { id: number }[] = [];
  for (const line of [12, 13]) made.push((await (await app.api("POST", "/api/comments", { path: CHECKOUT, side: "new", line, hunkId: "h", kind: "remark", body: `Text ${line}` })).json()) as { id: number });
  const [{ id }, other] = made;
  let changed = false;
  const posts: unknown[] = [];
  await page.route("**/api/discussions", (r) => r.fulfill({ json: { discussions: [] } }));
  await page.route("**/api/comments", async (r) => {
    const all = (await (await app.api("GET", "/api/comments")).json()) as { id: number }[];
    await r.fulfill({ json: all.filter((x) => made.some((m) => m.id === x.id)).map((x) => (x.id === id ? { ...x, sent: { link, changed } } : x)) });
  });
  await page.route(`**/api/comments/${id}`, async (r) => ((changed = true), await r.continue()));
  await page.route("**/api/send*", (r) => {
    if (r.request().method() === "GET") return r.fulfill({ json: [{ id, general: false, body: "New one", there: "Old one", updatedAt: "v2" }, { id: other.id, general: false, body: "Other", updatedAt: "v1" }] });
    posts.push(...(r.request().postDataJSON() as { comments: unknown[] }).comments);
    changed = false;
    return r.fulfill({ json: [{ id, link, updated: true }] });
  });
  await page.reload();
  await open(page, CHECKOUT);
  const card = page.locator(".comment-card", { hasText: "Text 12" });
  await expect(card.getByRole("link", { name: "sent" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Update in/ })).toHaveCount(0);
  await card.getByRole("button", { name: "Edit" }).click();
  await page.locator(".comment-box textarea").fill("New one");
  await page.getByRole("button", { name: "Save" }).click();
  const edited = page.locator(".comment-card", { hasText: "New one" });
  await expect(edited).toContainText("sent, edited since");
  await edited.getByRole("button", { name: /^Update in/ }).click();

  const win = page.getByRole("dialog", { name: /^Update a comment/ });
  await expect(win.getByRole("checkbox")).toHaveCount(1); // the other one is not at hand here
  await expect(win).toContainText("Old one");
  expect(posts).toEqual([]);
  await win.getByRole("button", { name: "Update 1 comment" }).click();
  await expect(win).toContainText("1 comment updated");
  await expect(win.getByRole("link", { name: "✓ Updated" })).toHaveAttribute("href", link);
  expect(posts).toEqual([expect.objectContaining({ id, body: "New one", there: "Old one", updatedAt: "v2" })]);
  await win.getByRole("button", { name: "Close" }).click();
  await expect(edited).not.toContainText("edited since");
  await expect(page.getByRole("button", { name: /^Update in/ })).toHaveCount(0);
  for (const m of made) await app.api("DELETE", `/api/comments/${m.id}`);
});

test("a review without a merge request offers no sending", async ({ app, review: page }) => {
  const { id } = (await (await app.api("POST", "/api/comments", { path: CHECKOUT, side: "new", line: 12, hunkId: "h", kind: "remark", body: "Here" })).json()) as { id: number };
  await page.reload();
  await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
  await expect(page.getByRole("button", { name: "Copy report" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Send to/ })).toHaveCount(0);
  await app.api("DELETE", `/api/comments/${id}`);
});

test("a discussion is checked, answered and resolved in the merge request", async ({ review: page }) => {
  const note = (author: string, body: string) => ({ author, body, createdAt: "2026-12-15T09:30:00Z", link: "https://gitlab.example.com/x#note_1" });
  const d = { id: "d/1", path: CHECKOUT, side: "new", line: 13, outdated: false, resolvable: true, resolved: false, check: undefined as object | undefined, notes: [note("Ann", "Why not an error?")] };
  const calls: string[] = [];
  let refuse = "";
  await page.route("**/api/discussions", (r) => r.fulfill({ json: { discussions: [d] } }));
  await page.route("**/api/discussions/**", (r) => {
    const what = new URL(r.request().url()).pathname.replace("/api/discussions/", "");
    calls.push(`${what} ${r.request().postData() ?? ""}`.trim());
    if (refuse) return r.fulfill({ status: 502, body: refuse });
    if (what === "check") {
      d.check = { status: "fixed", reason: "It returns an error now.", by: "guide" };
      return r.fulfill({ json: {} });
    }
    const body = r.request().postDataJSON() as { body?: string; resolved?: boolean };
    if (body.body) d.notes.push(note("Me", body.body));
    else d.resolved = !!body.resolved;
    return r.fulfill({ status: 204 });
  });
  await page.route("**/api/providers*", (r) => r.fulfill({ json: [{ id: "claude", name: "Claude", models: [{ id: "opus", name: "Opus" }], status: READY }] }));
  await fakeSettings(page);
  await page.route("**/api/guide/ask", (r) => r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders." })}\n\n` }));
  await page.reload();
  await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
  await page.locator(".talk-place").click();
  const card = page.locator(".cm-comment-widget .talk-card");
  await expect(card).toHaveCount(1);
  expect(calls).toEqual([]); // the texts of others go to the model only on request

  const talks = page.locator(".talks");
  await talks.getByRole("button", { name: "Check what is fixed" }).click();
  await expect(card).toContainText("Fixed");
  await expect(talks.getByRole("button", { name: "Check what is fixed" })).toHaveCount(0);
  await card.locator(".talk-line").click();
  await expect(card).toContainText("It returns an error now.");

  await card.getByRole("button", { name: "Reply" }).click();
  await page.keyboard.type("Thanks, wrc"); // no letter is a command of the editor
  refuse = "GitLab gives no access";
  await page.keyboard.press("Control+Enter");
  await expect(card).toContainText("GitLab gives no access");
  await expect(card.locator("textarea")).toHaveValue("Thanks, wrc");
  refuse = "";
  await card.getByRole("button", { name: "Send reply" }).click();
  await expect(card.locator(".talk-by")).toHaveCount(2);
  await expect(card.locator("textarea")).toHaveCount(0);

  await card.getByRole("button", { name: "Resolve" }).click();
  await expect(card).toHaveCount(0);
  await talks.getByRole("button", { name: /Resolved \(1\)/ }).click();
  await talks.locator(".talk-line").click();
  await talks.getByRole("button", { name: "Reopen" }).click();
  await expect(card).toHaveCount(1);
  expect(calls).toEqual(["check", 'd%2F1/replies {"body":"Thanks, wrc"}', 'd%2F1/replies {"body":"Thanks, wrc"}', 'd%2F1/resolved {"resolved":true}', 'd%2F1/resolved {"resolved":false}']);
});

test("a sent comment is settled together with its discussion", async ({ app, review: page }) => {
  const c = (await (await app.api("POST", "/api/comments", { path: CHECKOUT, side: "new", line: 13, hunkId: "h", kind: "blocker", body: "Negative" })).json()) as { id: number };
  const link = "https://gitlab.example.com/x#note_1";
  let resolved = false;
  await page.route("**/api/comments", async (r) => {
    const all = (await (await app.api("GET", "/api/comments")).json()) as { id: number }[];
    await r.fulfill({ json: all.filter((x) => x.id === c.id).map((x) => ({ ...x, sent: { link, changed: false } })) });
  });
  await page.route("**/api/discussions", (r) => r.fulfill({ json: { discussions: [{ id: "d", comment: c.id, path: CHECKOUT, side: "new", line: 13, outdated: false, resolvable: true, resolved, notes: [{ author: "Me", body: "**Blocker:** Negative", createdAt: "2026-12-15T09:30:00Z", link }] }] } }));
  await page.route("**/api/discussions/d/resolved", (r) => {
    ({ resolved } = r.request().postDataJSON() as { resolved: boolean });
    return r.fulfill({ status: 204 });
  });
  await page.reload();
  await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
  await page.locator(".comments-panel .cp-row").click();
  const card = page.locator(".comment-card");
  await expect(card.getByRole("link", { name: "sent" })).toHaveAttribute("href", link);
  await expect(page.locator(".talk-card")).toHaveCount(0); // the same text is not shown twice
  await card.getByRole("button", { name: "Resolve" }).click();
  await expect(card).toHaveCount(0);
  expect(resolved).toBe(true);
  expect(((await (await app.api("GET", "/api/comments")).json()) as { id: number; settled: boolean }[]).find((x) => x.id === c.id)!.settled).toBe(true);
  await app.api("DELETE", `/api/comments/${c.id}`);
});

test("code in languages without calls is listed, colored, and honest about names", async ({ review: page }) => {
  const part = page.locator(".route-part", { hasText: "Without routes" });
  await expect(part).toContainText("Without routes (2)");
  await expect(page.locator(".route-more", { hasText: "What calls TypeScript/JavaScript and Python code is not known yet" })).toBeVisible();
  const banner = page.locator(".route-banner", { hasText: "language server is needed" });
  await expect(banner).toContainText("TypeScript/JavaScript and Python");
  await banner.getByRole("button", { name: "Install…" }).click();
  await expect(page.locator(".code-languages .settings-title")).toBeInViewport();
  await page.locator(".guide-head").getByRole("button", { name: "Done" }).click();
  await page.locator(".route-row", { hasText: "MonthlyReport.render" }).click();
  const line = page.locator(".cm-line", { hasText: "Monthly report" });
  await expect(line.locator("span").first()).toBeVisible(); // it has colors
  await page.locator(".cm-line", { hasText: "for r in rows" }).last().getByText("rows").last().click({ modifiers: ["ControlOrMeta"] });
  await expect(page.getByText("What names stand for is not known in Python without its program: see the settings of the guide")).toBeVisible();
  await part.click();
  await expect(page.locator(".route-row", { hasText: "MonthlyReport.render" })).toHaveCount(0);
});

test("the program of a language is installed only after it was shown what is downloaded", async ({ review: page }) => {
  const tool = { id: "tsc", name: "TypeScript", command: "tsc", version: "7.0.2", runsProjectCode: false };
  const url = "https://registry.npmjs.org/@typescript/typescript-linux-x64/-/typescript-linux-x64-7.0.2.tgz";
  let installed = 0;
  let reopened = 0;
  await page.route("**/api/tools", (r) => r.fulfill({ json: [{ language: "ts", tool, found: null, package: { url, size: 27945990 } }] }));
  await page.route("**/api/tools/tsc/install", (r) => (installed++, r.fulfill({ json: { path: "/x/tsc", version: "7.0.2", from: "rabbithole" } })));
  await page.route("**/api/reopen", (r) => (reopened++, r.fulfill({ status: 204 })));
  await page.locator(".ide-right").getByRole("button", { name: "Settings", exact: true }).click();
  const box = page.locator(".code-language", { hasText: "TypeScript/JavaScript" });
  await expect(box).toContainText("Without TypeScript 7 only the structure is known.");
  await box.getByRole("button", { name: "Install…" }).click();
  await expect(box).toContainText(`Download TypeScript 7.0.2 (28 MB unpacked) from ${url}`);
  expect(installed).toBe(0);
  await box.getByRole("button", { name: "Cancel" }).click();
  await box.getByRole("button", { name: "Install…" }).click();
  await box.getByRole("button", { name: "Install", exact: true }).click();
  await expect.poll(() => reopened).toBe(1);
  expect(installed).toBe(1);
});

test("Escape closes the modules also after a click on a module", async ({ review: page }) => {
  for (const which of ["row", "detail"]) {
    await page.locator(".routes-title button").click();
    await page.locator(".modules-head").waitFor();
    await page.locator(".module-row").first().click();
    if (which === "detail") await page.locator(".module-detail").click({ position: { x: 5, y: 5 } });
    await page.keyboard.press("Escape");
    await expect(page.locator(".modules"), which).toHaveCount(0);
  }
});

test("a file from the search and a definition with Shift open in tabs beside", async ({ app, review: page }) => {
  const tabs = page.locator(".ide-center > .tabs-bar .tab");
  const names = () => tabs.evaluateAll((all) => all.map((t) => t.getAttribute("title")!.split("\n")[0].split("/").pop()));
  const closeAll = async () => {
    for (let n = await tabs.count(); n > 0; n--) {
      await tabs.first().locator(".close").click();
      await expect(tabs).toHaveCount(n - 1);
    }
  };
  await closeAll();
  await open(page, CHECKOUT);
  await expect(tabs.first()).toHaveClass(/passing/);

  // The search adds a tab, the file on screen stays.
  await page.getByRole("button", { name: "Open a file" }).click();
  await page.locator(".qo input").fill("runner.go");
  await page.keyboard.press("Enter");
  await expect(page.locator(".crumb-path")).toContainText("consumergroup/runner.go");
  await expect.poll(names).toEqual(["checkout.go", "runner.go"]);
  await expect(tabs.filter({ hasText: "runner.go" })).not.toHaveClass(/passing/);

  // Mod+Shift+click goes to the definition in a new tab right after the one on screen.
  await tabs.filter({ hasText: "checkout.go" }).click();
  await word(page, "func ValidateAndCalculateTotals", "Context").click({ modifiers: ["ControlOrMeta", "Shift"] });
  await expect(page.locator(".crumb-path")).toContainText("std/context/context.go");
  await expect.poll(names).toEqual(["checkout.go", "context.go", "runner.go"]);

  await closeAll();
});

const LEDGER = "internal/domain/ledger/ledger.go";
const byPath = async (page: Page, path: string) => {
  await page.keyboard.press("ControlOrMeta+p");
  await page.locator(".qo input").fill(path);
  await page.locator(".qo-row").first().waitFor();
  await page.keyboard.press("Enter");
};

test("from a call through an interface to what implements it", async ({ review: page }) => {
  await page.setViewportSize({ width: 1280, height: 1000 });
  await byPath(page, `${LEDGER}:16`);
  const call = "return d.Ledger.Book(amount + d.Clock.Now())";
  const button = page.locator(".pick-bar").getByRole("button", { name: "Implementations", exact: true });
  await page.locator(".cm-impl-mark").first().waitFor();

  await clickWord(page, call, "Book");
  await button.click();
  const list = page.locator(".usages");
  await expect(list).toContainText("Implementations of ledger.Book (2)");
  await expect(list.locator(".qo-row")).toHaveCount(2);
  await page.keyboard.type("Nothing");
  await page.keyboard.press("Enter");
  await expect(page.locator(".cm-activeLine")).toContainText("func (Nothing) Book(int) error");
  await page.keyboard.press("Alt+ArrowLeft");
  await expect(page.locator(".cm-activeLine")).toContainText(call);

  // The only one opens without a list; a key does the same as the button.
  await clickWord(page, call, "Now");
  await expect(button).toBeVisible();
  await page.keyboard.press("i");
  await expect(page.locator(".cm-activeLine")).toContainText("func (wall) Now() int");

  // Nothing is offered where there is nothing.
  await clickWord(page, call, "amount");
  await expect(page.locator(".pick-bar").getByRole("button", { name: "Usages", exact: true })).toBeVisible();
  await expect(button).toHaveCount(0);
  await page.keyboard.press("i");
  await expect(page.locator(".notice")).toContainText("Nothing in this repository implements amount");
});

test("an interface says what implements it", async ({ review: page }) => {
  await page.setViewportSize({ width: 1280, height: 1000 });
  await byPath(page, `${LEDGER}:4`);
  const mark = (line: string) => page.locator(".cm-line", { hasText: line }).first().locator(".cm-impl-mark");
  await expect(mark("type Ledger interface")).toHaveText("2 implementations");
  await expect(mark("Book(amount int) error")).toHaveText("2 implementations");
  await expect(mark("type Clock interface")).toHaveText("implemented by ledger.wall");
  await mark("type Ledger interface").click();
  await expect(page.locator(".usages")).toContainText("ledgers.go:3");
  await page.keyboard.press("Escape");
  await mark("type Clock interface").click();
  await expect(page.locator(".cm-activeLine")).toContainText("type wall struct{}");
});

test("a review without changes says why it is empty and what to do", async ({ page, app }) => {
  await page.route("**/api/review", async (r) => {
    const review = await (await r.fetch()).json();
    await r.fulfill({ json: { ...review, headRef: "HEAD", head: review.mergeBase, files: [] } });
  });
  await page.goto(app.url);
  const start = page.locator(".start-page");
  await expect(start).toContainText("HEAD has no commits that are not in main");
  await expect(start).toContainText("rabbithole my-branch");
  await expect(start).toContainText("A range shows commits only");
  await expect(start).not.toContainText("pick a route or a file");
});

test("changes that are not committed are named, and changed files are offered", async ({ page, app }) => {
  await page.route("**/api/review", async (r) => {
    const review = await (await r.fetch()).json();
    await r.fulfill({ json: { ...review, headRef: "HEAD", commit: review.mergeBase, worktree: true, uncommitted: true } });
  });
  const { head } = (await (await app.api("GET", "/api/review")).json()) as { head: string };
  await page.route("**/api/news", (r) => r.fulfill({ json: { head, next: { head: "b", commits: [], total: 0, files: true, ready: false } } }));
  await page.goto(app.url);
  await expect(page.locator(".shas")).toHaveText(/^[0-9a-f]{7} \+ uncommitted$/);
  await expect(page.locator(".news")).toContainText("Your files have changed");
});

test("a page that fails says so instead of staying blank", async ({ page, app }) => {
  await page.route("**/api/review", async (r) => {
    const review = await (await r.fetch()).json();
    await r.fulfill({ json: { ...review, files: [null] } });
  });
  await page.goto(app.url);
  await expect(page.locator(".fatal")).toContainText("has failed");
  await expect(page.getByRole("button", { name: "Reload" })).toBeVisible();
});

test.describe("a long review", () => {
  const HANDLERS = "internal/interface/http/handlers/handlers.go";
  const LEDGER = "internal/domain/ledger/ledger.go"; // not changed
  const box = (page: Page) => page.locator(".diff-host .comment-box textarea");
  const file = (page: Page, path: string) => page.locator(`.tree-file[title="${path}"]`).click();
  const write = async (page: Page, line: string, text: string) => {
    // A box that has just opened holds the code in place for some frames, also against the scrolling before a click.
    await expect(async () => {
      await page.locator(".cm-line", { hasText: line }).first().click({ position: { x: 2, y: 5 } });
      await expect(page.locator(".cm-activeLine", { hasText: line })).toHaveCount(1, { timeout: 200 });
    }).toPass();
    await page.keyboard.press("c");
    await page.locator(".comment-box textarea:focus").fill(text);
  };

  test("an unfinished comment survives scrolling, another comment and another file", async ({ review: page }) => {
    await page.setViewportSize({ width: 1280, height: 420 });
    await open(page, HANDLERS);
    await page.keyboard.press("w");
    await write(page, "func OrdersWithAVeryDescriptiveName", "Who may do this?");
    await write(page, "package handlers", "And this?");
    const code = page.locator(".cm-scroller");
    await page.locator(".cm-line", { hasText: "net/http" }).first().click({ position: { x: 2, y: 5 } });
    await code.evaluate((e) => (e.scrollTop = e.scrollHeight));
    await expect(box(page)).toHaveCount(0);
    await code.evaluate((e) => (e.scrollTop = 0));
    await expect(box(page).first()).toHaveValue("And this?");

    await page.setViewportSize({ width: 1280, height: 1000 });
    await file(page, "README.md");
    await expect(box(page)).toHaveCount(0);
    await file(page, HANDLERS);
    await expect(box(page)).toHaveCount(2);
    await expect(box(page).first()).toHaveValue("And this?");
    await expect(box(page).last()).toHaveValue("Who may do this?");
    // Esc in the box gives it up for good.
    for (let left = 1; left >= 0; left--) {
      await box(page).first().press("Escape");
      await expect(box(page)).toHaveCount(left);
    }
    await file(page, "README.md");
    await file(page, HANDLERS);
    await expect(page.locator(".cm-line").first()).toBeVisible();
    await expect(box(page)).toHaveCount(0);
  });

  test("a change of a saved comment survives another file", async ({ app, review: page }) => {
    const c = (await (await app.api("POST", "/api/comments", { path: CHECKOUT, side: "new", line: 13, hunkId: "h", kind: "remark", body: "As it was." })).json()) as { id: number };
    await page.reload();
    await open(page, CHECKOUT);
    const card = page.locator(".diff-host .comment-card", { hasText: "As it was." });
    await card.hover();
    await card.getByRole("button", { name: "Edit" }).click();
    await box(page).fill("As it is now.");
    await file(page, "README.md");
    await file(page, CHECKOUT);
    await expect(box(page)).toHaveValue("As it is now.");
    await box(page).press("Control+Enter");
    await expect(page.locator(".diff-host .comment-card", { hasText: "As it is now." })).toBeVisible();
    await expect(box(page)).toHaveCount(0);
    await app.api("DELETE", `/api/comments/${c.id}`);
  });

  test("an unfinished comment and the place in every file are there again after the tab was closed", async ({ app, review: page }) => {
    await page.setViewportSize({ width: 1280, height: 420 });
    await open(page, HANDLERS);
    await page.keyboard.press("w");
    await write(page, "func OrdersWithAVeryDescriptiveName", "Who may do this?");
    let asked = false;
    page.on("dialog", (d) => ((asked = true), void d.accept()));
    const saved = await page.waitForResponse((r) => r.url().endsWith("/api/place") && (r.request().postData() ?? "").includes("Who may do this?"));
    await saved.finished();
    await file(page, "README.md");
    await page.waitForTimeout(600);
    await page.close({ runBeforeUnload: true });
    expect(asked).toBe(false);

    const again = await page.context().newPage();
    await again.setViewportSize({ width: 1280, height: 420 });
    await again.goto(app.url);
    await expect(again.locator(".tab.active", { hasText: "README.md" })).toBeVisible();
    await again.locator(".tab", { hasText: "handlers.go" }).click();
    await expect(box(again)).toHaveValue("Who may do this?");
    await expect(again.locator(".cm-activeLine", { hasText: "func OrdersWithAVeryDescriptiveName" })).toBeInViewport();
    await box(again).press("Escape");
    await expect(box(again)).toHaveCount(0);
    await again.close();
  });

  test("a file opens where one was in it, also when it was only scrolled", async ({ review: page }) => {
    await page.setViewportSize({ width: 1280, height: 420 });
    await open(page, HANDLERS);
    await page.keyboard.press("w");
    const code = page.locator(".cm-scroller");
    const top = () => code.evaluate((e) => Math.round(e.scrollTop));
    await expect(page.locator(".whole")).toHaveCount(1);
    await code.evaluate((e) => (e.scrollTop = 260));
    await page.waitForTimeout(300);
    const before = await top();
    expect(before).toBeGreaterThan(100);
    await file(page, "README.md");
    await expect(page.locator(".tab.active", { hasText: "README.md" })).toBeVisible();
    await file(page, HANDLERS);
    await expect.poll(async () => Math.abs((await top()) - before)).toBeLessThan(3);
    await page.locator(".cm-line:visible", { hasText: "func OrdersWithAVeryDescriptiveName" }).first().click({ position: { x: 2, y: 5 } });
    const there = await top();
    await file(page, "README.md");
    await file(page, HANDLERS);
    await expect(page.locator(".cm-activeLine", { hasText: "func OrdersWithAVeryDescriptiveName" })).toBeInViewport();
    await expect.poll(async () => Math.abs((await top()) - there)).toBeLessThan(3);
  });

  test("new commits and closing the tab wait for an unfinished comment that could not be kept", async ({ app, review: page }) => {
    const { head } = (await (await app.api("GET", "/api/review")).json()) as { head: string };
    await page.route("**/api/news", (r) => r.fulfill({ json: { head, next: { head: "b", commits: ["more"], total: 1, files: false, ready: true } } }));
    await page.reload();
    await open(page, CHECKOUT);
    await page.route("**/api/place", (r) => (r.request().method() === "PUT" ? r.abort() : r.continue()));
    await write(page, "if quantity < 1", "Why not zero?");
    await file(page, "README.md");
    const news = page.locator(".news");
    await news.getByRole("button", { name: "Show" }).click();
    await expect(news).toContainText("could not be kept: save or close it first");
    let asked = "";
    page.once("dialog", (d) => ((asked = d.type()), void d.dismiss()));
    await page.close({ runBeforeUnload: true });
    await expect.poll(() => asked).toBe("beforeunload");
    await file(page, CHECKOUT);
    await expect(box(page)).toHaveValue("Why not zero?");
    await box(page).press("Escape");
  });

  test("a comment on a line the diff leaves out is shown", async ({ app, review: page }) => {
    const c = (await (await app.api("POST", "/api/comments", { path: "internal/domain/stock/stock.go", side: "new", line: 40, hunkId: "", kind: "remark", body: "Far below." })).json()) as { id: number };
    await page.reload();
    await file(page, "internal/domain/stock/stock.go");
    await expect(page.locator(".diff-host .comment-card", { hasText: "Far below." })).toHaveCount(1);
    await app.api("DELETE", `/api/comments/${c.id}`);
  });

  test("a comment in a file that is gone leads nowhere, and says so", async ({ app, review: page }) => {
    const c = (await (await app.api("POST", "/api/comments", { path: "internal/gone.go", side: "new", line: 4, hunkId: "", kind: "remark", body: "Not needed." })).json()) as { id: number };
    await page.reload();
    await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
    await page.locator(".cp-body", { hasText: "Not needed." }).click();
    await expect(page.locator(".notice")).toContainText("internal/gone.go is not in this commit any more");
    await expect(page.locator(".tab", { hasText: "gone.go" })).toHaveCount(0);
    await app.api("DELETE", `/api/comments/${c.id}`);
  });

  test("after new commits the way into unchanged files stays", async ({ app, review: page }) => {
    const { mergeBase } = (await (await app.api("GET", "/api/review")).json()) as { mergeBase: string };
    const frame = (path: string, line: number) => ({ path, line, label: path.split("/").pop() });
    await page.goto("about:blank");
    const stack = [frame(HANDLERS, 5), frame("internal/gone.go", 3), frame(LEDGER, 15)];
    await app.api("PUT", "/api/place", { v: 1, head: mergeBase, tabs: stack.map((f) => f.path), stack, future: [], blocks: [], bottom: "comments" });
    await page.goto(app.url);
    await expect(page.locator(".cm-activeLine", { hasText: "func (d *Desk) Pay" })).toBeVisible();
    await page.keyboard.press("Alt+ArrowLeft");
    await expect(page.locator(".tab.active", { hasText: "handlers.go" })).toBeVisible();
  });

  test("a page of an earlier version says that another window has gone on", async ({ review: page }) => {
    await page.route("**/api/diff/**", (r) => r.continue({ headers: { ...r.request().headers(), "x-rabbithole-head": "0".repeat(40) } }));
    await file(page, CHECKOUT);
    await expect(page.locator(".warning")).toContainText("another window has switched to a newer version");
  });
});

test.describe("the guide in trouble", () => {
  type Q = { kind: string; again?: boolean; cachedOnly?: boolean; messages?: { text: string }[] };
  const events = (...e: object[]) => ({ contentType: "text/event-stream", body: e.map((x) => `data: ${JSON.stringify(x)}\n\n`).join("") });
  const limit = { kind: "error", problem: "rate-limited", text: "resets 5pm" };
  const question = (page: Page) => page.locator(".guide > .guide-ask textarea");
  /** Answers questions; what is not answered stays on its way. */
  const guide = (page: Page, answer: (q: Q) => object[] | null) =>
    page.route("**/api/guide/ask", async (r) => {
      const q = r.request().postDataJSON() as Q;
      const e = answer(q) ?? (q.cachedOnly ? [{ kind: "none" }] : null);
      if (e) await r.fulfill(events(...e));
    });
  const clear = async (app: { api: (m: string, p: string) => Promise<Response> }) => {
    for (const t of (await (await app.api("GET", "/api/threads")).json()) as { id: string }[]) await app.api("DELETE", `/api/threads/${t.id}`);
  };

  test("a question that is not sent survives the settings, folding and closing the tab", async ({ app, review: page }) => {
    await guide(page, () => [{ kind: "done", text: "It checks orders." }]);
    await page.reload();
    await question(page).fill("Hello");
    await question(page).press("Enter");
    const thread = page.locator(".thread", { hasText: "Hello" });
    const reply = thread.getByPlaceholder("Reply…");
    await reply.fill("And then?");
    await question(page).fill("Why so?");
    await page.locator(".guide-head").getByRole("button", { name: "Settings" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await expect(question(page)).toHaveValue("Why so?");
    await thread.locator(".thread-title").click();
    await expect(reply).toHaveCount(0);
    await thread.locator(".thread-title").click();
    await expect(reply).toHaveValue("And then?");
    await expect.poll(async () => ((await (await app.api("GET", "/api/place")).json()) as { unsent: object } | null)?.unsent).toMatchObject({ new: "Why so?" });
    let asked = false;
    page.on("dialog", (d) => ((asked = true), void d.accept()));
    await page.reload();
    await expect(question(page)).toHaveValue("Why so?");
    await expect(reply).toHaveValue("And then?");
    expect(asked).toBe(false);
    await question(page).fill("");
    await reply.fill("");
    await clear(app);
  });

  test("a long conversation says what the guide no longer sees", async ({ app, review: page }) => {
    const long = "a ".repeat(30_000);
    const messages = ["Why?", long, "Really?", long, "So?", "Yes."].map((text, i) => ({ role: i % 2 ? "guide" : "user", text }));
    const thread = { v: 1, kind: "question", head: "x", updatedAt: 1, read: false, closed: false };
    await app.api("PUT", "/api/threads/l1", { ...thread, id: "l1", title: "Why?", messages });
    await app.api("PUT", "/api/threads/s1", { ...thread, id: "s1", title: "Short", messages: messages.slice(4) });
    await guide(page, (q) => (q.messages ? [{ kind: "by", by: { provider: "P", model: "m" }, ...(q.messages.length > 3 ? { leftOut: { after: 1, count: 1 } } : {}) }, { kind: "done", text: "It is." }] : null));
    await page.reload();
    for (const id of ["l1", "s1"]) {
      const reply = page.locator(`[data-thread="${id}"]`).getByPlaceholder("Reply…");
      await reply.fill("And now?");
      await reply.press("Enter");
      await expect(page.locator(`[data-thread="${id}"]`)).toContainText("It is.");
    }
    const note = page.locator('[data-thread="l1"] .thread-left');
    await expect(note).toHaveText("This conversation is long: the guide no longer sees the message after the first one. Repeat what matters in your question.");
    await expect(page.locator('[data-thread="s1"] .thread-left')).toHaveCount(0);
    await expect.poll(async () => ((await (await app.api("GET", "/api/threads")).json()) as { id: string; leftOut?: object; messages: object[] }[]).find((t) => t.id === "l1")).toMatchObject({ leftOut: { after: 1, count: 1 }, messages: { length: 8 } });
    await page.reload();
    await expect(note).toBeVisible();
    await clear(app);
  });

  test("an answer stays when a new one cannot be had", async ({ app, review: page }) => {
    const hint = { id: "k1", path: CHECKOUT, line: 13, hunkId: "h", kind: "risk", text: "Two at once" };
    let broken = true;
    await guide(page, (q) => (q.again ? (broken ? [{ kind: "text", text: "Half" }, limit] : [{ kind: "done", text: "It is new." }]) : [{ kind: "done", text: "It checks orders.", hints: [hint] }]));
    await app.api("PUT", "/api/threads/e1", { v: 1, id: "e1", kind: "explain", title: "checkout.New", head: "x", symbol: "x", updatedAt: 1, read: false, closed: false, messages: [{ role: "guide", text: "It makes one." }] });
    await page.reload();
    const overview = page.locator(".guide-body > section").first();
    await overview.getByTitle("Ask again").click();
    await expect(overview).toContainText("The usage limit of your account is reached. resets 5pm");
    await expect(overview).toContainText("It checks orders.");
    await expect(overview.locator(".guide-hints")).toContainText("Two at once");
    const thread = page.locator('[data-thread="e1"]');
    await thread.getByTitle("Explain again").click();
    await expect(thread).toContainText("resets 5pm");
    await expect(thread).toContainText("It makes one.");
    await expect(thread).not.toContainText("Half");
    broken = false;
    await thread.getByRole("button", { name: "Try again" }).click();
    await expect(thread).toContainText("It is new.");
    await expect(thread).not.toContainText("It makes one.");
    await overview.getByRole("button", { name: "Try again" }).click();
    await expect(overview).toContainText("It is new.");
    await expect(overview).not.toContainText("It checks orders.");
    await clear(app);
  });

  test("many questions at once leave the page its connections", async ({ app, review: page }) => {
    let open = 0;
    await guide(page, (q) => (q.kind !== "chat" ? [{ kind: "done", text: "It checks orders." }] : (open++, null)));
    await page.reload();
    for (let i = 0; i < 7; i++) {
      await question(page).fill(`Question ${i}`);
      await question(page).press("Enter");
    }
    await expect(page.locator(".thread .guide-wait")).toHaveCount(7);
    await page.waitForTimeout(200);
    expect(open).toBe(3);
    await page.locator(".thread", { hasText: "Question 0" }).getByRole("button", { name: "Stop" }).click();
    await expect.poll(() => open).toBe(4);
    await page.unrouteAll({ behavior: "ignoreErrors" });
    await clear(app);
  });

  test("a hidden look does not pass off half an answer as a whole one", async ({ review: page }) => {
    await guide(page, (q) => (q.kind === "look" ? null : [{ kind: "done", text: "It checks orders." }]));
    await page.reload();
    const row = page.locator(".look", { hasText: "Concurrency" });
    await row.getByRole("button", { name: "Look", exact: true }).click();
    await page.locator(".guide-head").getByRole("button", { name: "Settings" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await expect(row.locator(".look-state")).toHaveText("looking…");
    await row.getByRole("button", { name: "Hide" }).click();
    await expect(row.getByRole("button", { name: "Look", exact: true })).toBeVisible();
    await page.unrouteAll({ behavior: "ignoreErrors" });
  });
});
