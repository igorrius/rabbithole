import type { Page } from "@playwright/test";
import { clickWord, expect, test, type App } from "./app";
import { expectTidy } from "./tidy";

const CHECKOUT = "internal/application/checkout/checkout.go";
const LONG = "Why does a negative quantity end as zero here? See internal/interface/http/handlers/handlers.go:11, the caller cannot tell it from an empty order, so the customer sees a free delivery.";

const note = (author: string, body: string) => ({ author, body, createdAt: "2026-12-15T09:30:00Z", link: "https://gitlab.example.com/team/shop/-/merge_requests/7#note_1" });
const discussions = {
  discussions: [
    { id: "g", path: "", side: "new", line: 0, outdated: false, resolved: false, notes: [note("Olena Kovalenko", "## Looks good\n\nTwo questions about the limits below.")] },
    { id: "a", path: CHECKOUT, side: "new", line: 13, outdated: false, resolved: false, resolvable: true, check: { status: "partly", reason: `${CHECKOUT}:14 refuses them, but the caller in internal/interface/http/handlers/handlers.go:11 still cannot tell why.`, by: "guide" }, notes: [note("Olena Kovalenko", LONG), note("Maksym Oleksandrovych Verkhovynets-Zahorodnii", "Good point, `ValidateAndCalculateTotals` should return an error:\n\n```go\nif quantity > Limit { return 0 } // a line of code that is longer than the panel, so it scrolls inside of its own block\n```")] },
    { id: "b", path: CHECKOUT, side: "new", line: 14, outdated: true, movedFrom: "internal/application/orders/validate_and_calculate_totals_of_wholesale_orders.go", renamedFrom: "ValidateAndCalculateTotals", resolved: false, resolvable: true, check: { status: "fixed", reason: "", by: "guide" }, notes: [note("Maksym Oleksandrovych Verkhovynets-Zahorodnii", LONG), note("ann", "Yes"), note("ann", "Done")] },
    { id: "c", path: CHECKOUT, side: "new", line: 11, outdated: false, resolved: true, resolvable: true, notes: [note("ann", "Is this exported on purpose?")] },
  ],
};

const SIZES = [
  { width: 1600, height: 950 },
  { width: 1280, height: 720 },
  { width: 1000, height: 700 },
  // Fonts differ between systems; some are a good deal wider.
  { width: 1000, height: 700, spacing: "0.7px" },
];

/** Comments, conversations and a proposed module, so that no panel is empty. */
async function fill(app: App, page: Page): Promise<void> {
  const { head } = (await (await app.api("GET", "/api/review")).json()) as { head: string };
  const have = (await (await app.api("GET", "/api/comments")).json()) as unknown[];
  if (have.length === 0) {
    for (const [i, kind] of ["blocker", "question", "remark", "note"].entries())
      await app.api("POST", "/api/comments", { path: i === 3 ? "README.md" : CHECKOUT, side: "new", line: i === 3 ? 3 : 10 + i, hunkId: "h", kind, body: i % 2 ? "Is this used?" : LONG });
    const thread = { v: 1, kind: "question", title: "What does it do?", head, symbol: "example.com/shop/internal/application/checkout.ValidateAndCalculateTotals", path: CHECKOUT, line: 11, updatedAt: 1 };
    const messages = [{ role: "user", text: "What does it do?" }, { role: "guide", text: `It **checks** the order.\n\n- \`ValidateAndCalculateTotals\` compares the quantity with \`Limit\`\n- see [the test](internal/application/checkout/checkout_test.go:8)\n\n\`\`\`go\nif quantity > Limit { return 0 } // a line of code that is longer than the panel\n\`\`\`` }];
    await app.api("PUT", "/api/threads/open", { ...thread, id: "open", read: false, closed: false, messages, leftOut: { after: 1, count: 12 }, fragment: { text: "ValidateAndCalculateTotals(r.Context(), 2)" } });
    await app.api("PUT", "/api/threads/read", { ...thread, id: "read", read: true, closed: true, messages, fragment: { text: "quantity * price(ctx)" } });
  }
  const places = [{ label: "consume orders.created", site: { path: "internal/interface/kafka/consumergroup/runner.go", line: 16, col: 9 } }];
  await page.route("**/api/drafts", (r) => r.fulfill({ json: [{ id: "d_1", module: "", code: "export const info = {};", by: "Claude", found: { info: { name: "Kafka through consumergroup", tag: "kafka", description: "Topics passed to consumergroup.Runner, and the code that handles their messages." }, places, total: 1, unseen: [] } }] }));
}

for (const { spacing, ...size } of SIZES) {
  const name = `${size.width}${spacing ? "-wide-font" : ""}`;
  test.describe(name, () => {
    test.use({ viewport: size });

    test.beforeEach(async ({ app, page }) => {
      await fill(app, page);
      if (spacing)
        await page.addInitScript((s) => {
          const style = document.createElement("style");
          style.textContent = `*:not(.cm-scroller *) { letter-spacing: ${s} !important; }`;
          document.addEventListener("DOMContentLoaded", () => document.head.append(style));
        }, spacing);
    });

    const look = async (page: Page, panel: string, what: string) => {
      await expectTidy(page, panel, what);
      await page.screenshot({ path: `e2e/out/${name}-${what.replace(/\W+/g, "-")}.png` });
    };

    test("sidebar", async ({ review: page }) => {
      await look(page, ".ide-header", "header");
      for (const show of await page.locator(".route-banner").getByRole("button", { name: "Show", exact: true }).all()) await show.click();
      await look(page, ".ide-left", "routes");
      await page.locator(".route-search").fill("customers");
      await look(page, ".ide-left", "a search");
      await page.locator(".route-search").fill("");
      for (const part of ["Tests", "Deleted"]) await page.locator(".route-tree .tree-dir", { hasText: part }).click();
      await page.locator(".route-tree").evaluate((e) => e.scrollTo(0, e.scrollHeight));
      await look(page, ".ide-left", "tests and deleted");
      await page.getByRole("tab", { name: "All files" }).click();
      await page.locator(".unchanged").first().waitFor();
      await look(page, ".ide-left", "all files");
      await page.getByRole("tab", { name: /^Changed/ }).click();
    });

    test("languages without calls", async ({ review: page }) => {
      await page.locator('.tree-file[title="web/src/orders/OrdersOfACustomer.tsx"]').click();
      await page.locator(".cm-line", { hasText: "Shows the orders" }).waitFor();
      await look(page, ".ide-left", "code without routes");
      await look(page, ".ide-center", "code in TypeScript");
    });

    test("a new release, and what can go wrong with it", async ({ review: page }) => {
      let state: object = {};
      await page.route("**/api/update", (r) => r.fulfill({ json: { version: "dev", latest: "v10.20.30", stage: "", percent: 0, ...state } }));
      const bar = page.locator(".update");
      for (const [what, s] of [
        ["a new release", {}],
        ["an update on its way", { stage: "installing", percent: 40 }],
        ["a failed update", { error: "replace /usr/local/bin/rabbithole: open /usr/local/bin/.rabbithole-123456: permission denied" }],
        ["another version runs", { version: "v10.20.30" }],
      ] as const) {
        state = s;
        await page.reload();
        await bar.waitFor();
        await look(page, ".ide-header", what);
      }
    });

    test("changes that are not committed", async ({ review: page }) => {
      await page.route("**/api/review", async (r) => {
        const review = await (await r.fetch()).json();
        await r.fulfill({ json: { ...review, headRef: "uncommitted changes", worktree: true, uncommitted: true, warnings: ["assets/film.mp4 is new and too large to review (120 MB), so it is left out"] } });
      });
      await page.reload();
      await page.locator(".shas", { hasText: "+ uncommitted" }).waitFor();
      await look(page, ".ide-header", "uncommitted changes");
    });

    test("code with notes, a picked piece and a comment", async ({ review: page }) => {
      await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
      await page.locator(".ctx-callers").first().waitFor();
      await look(page, ".ide-center", "code");
      await page.locator(".whole-file").click();
      await expect(page.locator(".cm-l-del")).toHaveCount(0);
      await expect(page.locator(".tab-whole")).toHaveCount(1);
      await look(page, ".ide-center", "the whole file");
      await look(page, ".tabs-bar", "view modes");
      await page.locator(".whole-file").click();
      await expect(page.locator(".cm-l-del")).not.toHaveCount(0);
      for (const t of await page.locator(".ctx-toggle").all()) if (await t.isVisible()) await t.click();
      await look(page, ".ide-center", "opened blocks");
      await page.locator('.tree-file[title="internal/interface/http/handlers/handlers.go"]').click();
      await page.locator(".cm-route-mark").first().waitFor();
      await look(page, ".ide-center", "handlers of routes");
      await page.keyboard.press("Control+p");
      await page.keyboard.type("main.go");
      await page.keyboard.press("Enter");
      await page.locator(".cm-route-mark").nth(3).waitFor();
      await look(page, ".ide-center", "registered routes");
      // force: a row that does not fit is clicked through its copy, see FullRow
      await page.locator(".route-row .caret", { hasText: "▸" }).first().click({ force: true });
      await page.locator(".route-row:not(.entry)").first().click({ force: true });
      await look(page, ".breadcrumb", "path of a route");
    });

    test("notes of the guide in the code and beside the scrollbar", async ({ review: page }) => {
      const hints = (["risk", "security"] as const).map((kind, i) => ({ id: kind, path: CHECKOUT, line: [6, 13][i], hunkId: "h", kind, text: "Is every order checked before it is paid?" }));
      await page.route("**/api/guide/ask", (r) => (r.request().postDataJSON() as { kind: string }).kind !== "overview" ? r.fallback() : r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders.", hints })}\n\n` }));
      await page.reload();
      await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
      await expect(page.locator(".cm-hint-marks i")).toHaveCount(2); // the file may open at a saved place, below its first function
      await look(page, ".ide-center", "notes of the guide");
    });

    test("markers in the code and in their panel", async ({ app, review: page }) => {
      const real = (await (await app.api("GET", "/api/markers")).json()) as { kinds: object[]; markers: object[] };
      const symbol = (name: string) => ({ id: name, name, pkg: "example.com/shop", signature: "", kind: "func", loc: { path: "main.go", line: 9, col: 1 } });
      const places = ["main", "ShipmentsWithAVeryDescriptiveName", "RefundsWithAVeryDescriptiveName", "price"].map((n, i) => ({ from: n, to: "x", kind: "call", site: { path: "internal/interface/http/handlers/handlers.go", line: 12 + i, col: 1 }, symbol: symbol(n) }));
      const contract = { id: "c", kind: "contract", path: CHECKOUT, line: 9, hunkId: "", text: "The signature has changed. It was: func ValidateAndCalculateTotals(ctx context.Context, quantity int, customer string) (int, error)", places, total: 30 };
      await page.route("**/api/markers", (r) => r.fulfill({ json: { kinds: real.kinds, markers: [contract, { ...contract, id: "d", done: "dismissed" }, ...real.markers] } }));
      await page.reload();
      await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
      await page.locator(".marker-line").first().waitFor();
      await look(page, ".ide-center", "a marker with places");
      await page.locator(".marker-line a", { hasText: "+27" }).click();
      await look(page, ".ide-center", "a marker with all places");
      await page.locator(".bottom-tabs .tab", { hasText: "Markers" }).click();
      await page.getByRole("button", { name: /Dismissed/ }).last().click();
      await look(page, ".ide-bottom", "markers");
      await look(page, ".ide-header", "header with markers");

      const analysis = (await (await app.api("GET", "/api/analysis")).json()) as object;
      const partial = { ...analysis, mode: "partial", problems: [{ package: "gitlab.example.com/platform/a-rather-long-name-of-a-service", message: "go: go.mod requires go >= 1.99.0 (running go 1.27.4; GOTOOLCHAIN=local)" }] };
      await page.route("**/api/analysis/events*", (r) => r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify(partial)}\n\n` }));
      await page.reload();
      await page.locator(".bottom-tabs .tab", { hasText: "Markers" }).click();
      await page.locator(".marker-missed").waitFor();
      await look(page, ".ide-bottom", "markers of code that does not compile");
    });

    test("start here", async ({ app, review: page }) => {
      const real = (await (await app.api("GET", "/api/start")).json()) as object[];
      const more = Array.from({ length: 9 }, (_, i) => ({ ...real[0], id: `x${i}`, name: `AFunctionWithAVeryLongNameThatDoesNotFitAnywhere${i}`, level: ["high", "medium", "low"][i % 3], hunkIds: [`x${i}`], reasons: ["used in 14 other places", "120 new lines", "no test reaches it", "touches money and access rights", "⚑ Contract, Resources", "runs from POST /api/v1/organizations/{organization}/refunds/{id}/actions and 3 more"] }));
      await page.route("**/api/start", (r) => r.fulfill({ json: [...more, ...real] }));
      await page.route("**/api/companions", (r) => r.fulfill({ json: [{ path: "internal/interface/http/handlers/a_file_with_a_rather_long_name_that_does_not_fit_anywhere_test.go", with: CHECKOUT, together: 8, of: 10 }] }));
      await page.route("**/api/place", (r) => (r.request().method() === "GET" ? r.fulfill({ json: null }) : r.fulfill({ status: 204 })));
      await page.reload();
      await page.locator(".start-page .start-row").nth(7).waitFor();
      await look(page, ".ide-center", "start page");
      await page.locator(".start-page").getByRole("button", { name: /^Show all/ }).click();
      await page.locator(".start-page").evaluate((e) => e.scrollTo(0, e.scrollHeight));
      await look(page, ".ide-center", "start page to its end");
      await page.locator(".bottom-tabs .tab", { hasText: "Start here" }).click();
      await look(page, ".ide-bottom", "start in a tab");
    });

    test("what entry points do differently", async ({ review: page }) => {
      const at = { id: "m.F", name: "ARepositoryWithALongName.SaveWhatTheCustomerHasOrdered", pkg: "example.com/shop/internal/infrastructure/postgres", signature: "", kind: "method", loc: { path: CHECKOUT, line: 9, col: 6 } };
      const entry = (label: string) => ({ symbol: "m.F", kind: "http", tag: "http", label, site: at.loc });
      const effects = (...texts: string[]) => texts.map((text) => ({ kind: text.startsWith("reads") ? "database" : "service", text, at, line: 11 }));
      const reads = ["orders", "customers", "warehouses", "prices", "discounts", "invoices"].map((t) => `reads ${t}`);
      const routes = [
        ...Array.from({ length: 7 }, (_, i) => ({ entry: entry(`POST /api/v1/organizations/{organization}/warehouses/{id}/actions/${i}`), status: "changed", gained: effects("calls https://rates.example.com/v1/organizations/currencies/exchange", "writes a_table_with_a_name_longer_than_usual_for_tables"), lost: effects("sends messages to orders.created.v1") })),
        { entry: entry("GET /api/v1/rates"), status: "new", gained: effects(...reads), lost: [] },
        { entry: entry("GET /api/v1/old"), status: "gone", gained: [], lost: effects("reads orders") },
      ];
      await page.route("**/api/behavior", (r) => r.fulfill({ json: { routes, partial: true, compared: true } }));
      await page.reload();
      await page.locator(".bottom-tabs .tab", { hasText: "Behavior (9)" }).click();
      await look(page, ".ide-bottom", "behavior");
      await page.getByRole("button", { name: /with the same difference/ }).click();
      await page.getByRole("button", { name: "and reads 4 more" }).click();
      await page.locator(".bottom-body").evaluate((e) => e.scrollTo(0, e.scrollHeight));
      await look(page, ".ide-bottom", "behavior to its end");
    });

    test("where values from requests go", async ({ review: page }) => {
      const symbol = { id: "m.F", name: "ARepositoryWithALongName.SaveWhatTheCustomerHasOrdered", pkg: "example.com/shop/internal/infrastructure/postgres", signature: "", kind: "method", loc: { path: CHECKOUT, line: 9, col: 6 } };
      const step = (line: number) => ({ symbol, line });
      const end = (sql: string, text = false) => ({ sql, text, steps: [step(9), step(10), step(11), step(12)] });
      const entry = (i: number) => ({ symbol: "m.F", kind: "http", tag: "http", label: `POST /api/v1/organizations/{organization}/warehouses/{id}/actions/${i}`, site: symbol.loc });
      const check = (i: number, weak = false) => ({ ...step(10 + i), text: `utf8.RuneCountInString(in.TheNameOfTheCustomer${i}) > maxLengthOfTheNameOfACustomer`, weak });
      const values = [
        { name: "sort", checks: [], ends: [end("reads orders", true)] },
        { name: "delivery.address.additionalInformation", checks: [], ends: [end("writes a_table_with_a_name_longer_than_usual_for_tables")] },
        { name: "customer", checks: [0, 1, 2, 3, 4].map((i) => check(i, i > 3)), ends: ["orders", "customers", "invoices", "audit_log"].map((t) => end(`writes ${t}`)) },
        { name: "quantity", kind: "number", checks: [], ends: [end("writes orders")] },
      ];
      await page.route("**/api/input", (r) => r.fulfill({ json: { known: true, partial: true, routes: [{ entries: [entry(1), entry(2)], values }] } }));
      await page.reload();
      await page.locator(".bottom-tabs .tab", { hasText: "Input (4)" }).click();
      await look(page, ".ide-bottom", "input");
      await page.getByRole("button", { name: "4 more" }).click();
      await expect(page.locator(".input-value", { hasText: "customer" }).locator(".input-check")).toHaveCount(5);
      await page.locator(".bottom-body").evaluate((e) => e.scrollTo(0, e.scrollHeight));
      await look(page, ".ide-bottom", "input to its end");
    });

    test("rules of the team", async ({ review: page }) => {
      const place = (i: number) => ({ path: "internal/interface/http/handlers/a_file_with_a_rather_long_name_that_does_not_fit.go", line: 10 + i, text: `SaveWhatTheCustomerHasOrdered${i} begins a transaction itself instead of taking the one from the context` });
      const rule = { id: "tx", name: "Transactions", description: "Repositories take the transaction from the context and never begin one of their own, so that a use case can put several of them together.", version: 2, by: "Claude", changedAt: "2026-12-16T10:00:00Z", code: "export const info = () => ({});\n".repeat(30), previous: true };
      const draft = { id: "r_1", rule: "tx", was: "Transactions", code: rule.code, by: "Claude", found: { info: { name: "Transactions", description: rule.description }, places: [place(0), place(1)], all: 41, examples: Array.from({ length: 12 }, (_, i) => place(i)) } };
      await page.route("**/api/rules", (r) => r.fulfill({ json: { rules: [rule, { ...rule, id: "old", name: "A_rule_with_a_name_of_thirty_", problem: "It was written for another version of rabbithole." }], drafts: [draft] } }));
      await page.reload();
      await page.locator(".bottom-tabs .tab", { hasText: "Markers" }).click();
      await page.getByRole("button", { name: "A rule is waiting for your decision" }).waitFor();
      await look(page, ".ide-bottom", "markers with a drafted rule");
      await page.getByRole("button", { name: "A rule is waiting for your decision" }).click();
      await page.locator(".module-detail .rule-place").first().waitFor();
      await look(page, ".qo-backdrop > *", "a drafted rule");
      await page.locator(".modules .module-row").last().click();
      await look(page, ".qo-backdrop > *", "a rule");
    });

    test("what to read next", async ({ app, review: page }) => {
      type Node = { symbol: { id: string; name: string }; children?: Node[] };
      const tree = (await (await app.api("GET", "/api/routes")).json()) as { routes: { root: Node }[] };
      for (const { root } of tree.routes) {
        const [child] = root.children ?? [];
        if (child) root.children = Array.from({ length: 6 }, (_, i) => ({ ...child, symbol: { ...child.symbol, id: i ? `x${i}` : child.symbol.id, name: i ? `AFunctionWithAVeryLongName${i}` : child.symbol.name } }));
      }
      await page.route("**/api/routes", (r) => r.fulfill({ json: tree }));
      await page.route("**/api/place", (r) => (r.request().method() === "GET" ? r.fulfill({ json: null }) : r.fulfill({ status: 204 })));
      await page.reload();
      await page.locator(".route-row.entry").first().click({ force: true });
      await page.locator(".next-go").waitFor();
      await look(page, ".breadcrumb", "the next step");
      await page.locator(".next-left").click();
      await page.locator(".next-menu").waitFor();
      await look(page, ".next-menu", "what is left");
      await page.keyboard.press("Escape");
      await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
      await page.locator(".never-opened").waitFor();
      await look(page, ".ide-bottom", "what was never opened");
    });

    test("a file squeezed to one name", async ({ review: page }) => {
      await page.locator('.tree-file[title="internal/domain/stock/stock.go"]').click();
      await page.locator(".cm-line", { hasText: "const Shelves = 9" }).locator("span", { hasText: /^Shelves$/ }).first().click();
      await page.locator(".cm-same").first().waitFor();
      await page.keyboard.down("h");
      await page.locator(".only-same-count").waitFor();
      await look(page, ".ide-center", "one name only");
      await page.keyboard.up("h");
    });

    test("code of a library", async ({ review: page }) => {
      await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
      await page.locator(".cm-line", { hasText: "func ValidateAndCalculateTotals" }).locator("span", { hasText: /^Context$/ }).first().click({ modifiers: ["ControlOrMeta"] });
      await page.locator(".library-note").waitFor();
      await look(page, ".ide-center", "library");
    });

    test("comments and report", async ({ review: page }) => {
      await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
      await look(page, ".ide-bottom", "comments");
      await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
      await page.locator(".report-item").first().waitFor();
      await look(page, ".ide-bottom", "report");
      await page.locator(".bottom-tabs .tab", { hasText: "Flow" }).click();
      await page.waitForTimeout(300);
      await look(page, ".ide-bottom", "flow");
    });

    test("discussions of the merge request", async ({ review: page }) => {
      await page.route("**/api/place", (r) => (r.request().method() === "PUT" ? r.fulfill({ status: 204 }) : r.fallback())); // the next test starts at the top
      await page.route("**/api/review", async (r) => r.fulfill({ json: { ...((await (await r.fetch()).json()) as object), service: "GitLab" } }));
      await page.route("**/api/discussions", (r) => r.fulfill({ json: discussions }));
      await page.reload();
      await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
      await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
      await page.locator(".talk-place", { hasText: "13" }).click();
      await page.locator(".cm-comment-widget .talk-line").first().waitFor();
      const texts = await page.locator(".cm-comment-widget .comment-body").evaluateAll((all) => all.map((e) => e.getBoundingClientRect().width));
      expect(Math.min(...texts, 1000), "no text is a narrow column").toBeGreaterThan(150);
      await look(page, ".ide-center", "discussions in the code");
      await page.locator(".cm-comment-widget .talk-line").first().click();
      await page.locator(".cm-comment-widget .talk-note").first().waitFor();
      await look(page, ".ide-center", "an unfolded discussion");
      await page.getByRole("button", { name: /Resolved/ }).click();
      await page.locator(".talks").scrollIntoViewIfNeeded();
      await page.locator(".bottom-body").evaluate((e) => e.scrollTo(0, e.scrollHeight));
      await look(page, ".ide-bottom", "discussions in the panel");
      await page.locator(".talks .talk-line").first().click();
      await page.locator(".talks").getByRole("button", { name: "Reply", exact: true }).click();
      await look(page, ".ide-bottom", "an unfolded discussion in the panel");
      await page.unroute("**/api/discussions");
      await page.route("**/api/discussions", (r) => r.fulfill({ json: { discussions: [], problem: "GitLab gives no access (401 Unauthorized). A token that can read is needed: run `rabbithole init gitlab https://gitlab.example.com`" } }));
      await page.reload();
      await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
      await page.locator(".bottom-body").evaluate((e) => e.scrollTo(0, e.scrollHeight));
      await look(page, ".ide-bottom", "no access to the discussions");
    });

    test("comments on their way to the merge request", async ({ app, review: page }) => {
      await page.route("**/api/discussions", (r) => r.fulfill({ json: discussions }));
      const all = (await (await app.api("GET", "/api/comments")).json()) as { id: number; kind: string; body: string }[];
      await page.route("**/api/comments", (r) => r.fulfill({ json: all.map((c, i) => (i === 1 ? { ...c, sent: { link: "https://gitlab.example.com/x#note_1", changed: true } } : c)) }));
      await page.route("**/api/send", (r) => r.fulfill({ json: r.request().method() === "GET" ? all.map((c, i) => ({ id: c.id, general: i === 2, body: `**${c.kind}:** ${c.body}`, updatedAt: "2026-12-16T10:00:00Z", ...(i === 1 ? { there: `**Question:** The text of before, which is long enough to need more than one line in the window: ${"and so on, ".repeat(12)}\n\n- with a list` } : {}), ...(i === 3 ? { problem: "the comment was not found in the merge request; it may have been deleted there" } : {}) })) : all.map((c) => ({ id: c.id, error: "GitLab gives no access (403 Forbidden). A token that can write is needed: run `rabbithole init --write gitlab https://gitlab.example.com`" })) }));
      await page.reload();
      await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
      await page.getByRole("button", { name: /^Send to/ }).waitFor();
      await look(page, ".ide-bottom", "report that can be sent");
      await page.getByRole("button", { name: /^Send to/ }).click();
      await page.locator(".send-item").first().waitFor();
      await look(page, ".send", "what would be sent");
      await page.getByRole("button", { name: /^Send \d/ }).click();
      await page.locator(".send-error").first().waitFor();
      await look(page, ".send", "what could not be sent");
    });

    test("comments the guide takes for dealt with, and dismissed notes", async ({ app, review: page }) => {
      const all = ((await (await app.api("GET", "/api/comments")).json()) as { kind: string }[]).map((c) => (c.kind === "note" ? c : { ...c, headSha: "earlier", check: { status: c.kind === "blocker" ? "partly" : "fixed", reason: `${CHECKOUT}:14 refuses them, but the caller in internal/interface/http/handlers/handlers.go:11 still cannot tell why.`, by: "guide" } }));
      await page.route("**/api/comments", (r) => r.fulfill({ json: all }));
      const hints = [1, 2].map((i) => ({ id: `d${i}`, path: CHECKOUT, line: 12 + i, hunkId: "h", kind: "security", text: "Anyone can ask for a negative quantity, and nobody would notice.", done: "dismissed" }));
      await page.route("**/api/guide/ask", (r) => (r.request().postDataJSON() as { kind: string }).kind !== "overview" ? r.fallback() : r.fulfill({ contentType: "text/event-stream", body: `data: ${JSON.stringify({ kind: "done", text: "It checks orders.", hints })}\n\n` }));
      await page.reload();
      await page.getByRole("button", { name: "Dismissed (2)" }).click();
      await look(page, ".ide-right", "dismissed notes");
      await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
      await look(page, ".ide-bottom", "comments to confirm");
      await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
      await page.locator(".report-note").first().waitFor();
      await look(page, ".ide-bottom", "report to confirm");
    });

    test("guide and settings", async ({ review: page }) => {
      await page.route("**/api/tools", (r) => r.fulfill({ json: [{ language: "ts", tool: { id: "tsc", name: "TypeScript", command: "tsc", version: "7.0.2", runsProjectCode: false }, found: null, package: { url: "https://registry.npmjs.org/@typescript/typescript-linux-x64/-/typescript-linux-x64-7.0.2.tgz", size: 27945990 } }] }));
      await page.locator(".archive .guide-toggle").click();
      await look(page, ".ide-right", "guide");
      await page.locator(".ide-right").getByRole("button", { name: "Settings", exact: true }).click();
      await page.locator(".settings label").first().waitFor();
      await look(page, ".ide-right", "settings");
      await page.locator(".code-languages").scrollIntoViewIfNeeded();
      await look(page, ".ide-right", "programming languages");
      await page.locator(".code-language").getByRole("button", { name: "Install…" }).click();
      await page.locator(".code-language-ask").scrollIntoViewIfNeeded();
      await look(page, ".ide-right", "installing a program");
    });

    test("settings with providers in every state", async ({ review: page }) => {
      const status = { program: "", version: "", problem: "", detail: "", fix: "" };
      const modelsError = "Get https://gateway.internal.example.com/v1/models: connection refused";
      const provider = (id: string, name: string, more: object) => ({ id, name, experimental: true, models: [], status, ...more });
      await page.route("**/api/providers", (r) =>
        r.fulfill({
          json: [
            provider("first", "The first provider", { modelsError, allowRetention: false }),
            provider("second", "A provider with a name that is rather long", { status: { ...status, problem: "signed-out", fix: "rabbithole init --provider second" } }),
            provider("third", "Third", { status: { ...status, problem: "not-set-up", fix: "rabbithole init --provider third" } }),
            provider("fourth", "Fourth", { status: { ...status, problem: "unknown", detail: modelsError } }),
            provider("api", "Another API (OpenAI, Ollama, LM Studio…)", { status: { ...status, problem: "not-set-up", fix: "rabbithole init --provider api" } }),
          ],
        }),
      );
      await page.route("**/check", (r) => r.fulfill({ json: { problem: "failed", detail: modelsError, tookMs: 1, cost: 0 } }));
      await page.locator(".ide-right").getByRole("button", { name: "Settings", exact: true }).click();
      await page.locator(".settings-provider").nth(2).waitFor();
      await look(page, ".ide-right", "settings-providers");
      await page.locator(".settings").getByRole("button", { name: "Connect a provider" }).click();
      await page.locator(".settings-provider").nth(4).waitFor();
      await look(page, ".ide-right", "settings-connect");
      await page.locator(".settings").getByRole("button", { name: "Other…" }).first().click();
      await page.getByRole("textbox", { name: "Model for the overview: thorough" }).fill("some-vendor/a-model-with-a-long-name-preview");
      await page.locator(".settings").getByRole("button", { name: "Check", exact: true }).click();
      await page.locator(".settings-bad", { hasText: "could not answer" }).waitFor();
      await page.locator(".settings-bad", { hasText: "could not answer" }).scrollIntoViewIfNeeded();
      await look(page, ".ide-right", "settings-typing");
    });

    test("a long list of models, and what an answer has cost", async ({ review: page }) => {
      const status = { program: "", version: "", problem: "", detail: "", fix: "" };
      const models = Array.from({ length: 300 }, (_, i) => ({ id: `some-vendor/a-model-with-a-long-name-${i}-preview`, name: `Some Vendor: A Model With A Long Name ${i} Preview`, context: 1_048_576, price: { input: 0.075, output: 112.5 } }));
      const claude = { id: "claude", name: "Claude", models: ["Opus", "Sonnet", "Haiku"].map((name) => ({ id: name.toLowerCase(), name, subscription: true })), status: { ...status, program: "Claude Code", version: "2.1.0" } };
      await page.route("**/api/providers", (r) => r.fulfill({ json: [claude, { id: "many", name: "Many", allowRetention: false, models, status }] }));
      await page.route("**/api/settings", async (r) => {
        const res = await r.fetch();
        await r.fulfill({ json: { ...((await res.json()) as object), recent: [{ provider: "claude", id: "opus" }, { provider: "many", id: models[7].id }] } });
      });
      const events = [{ kind: "text", text: "It adds totals." }, { kind: "cost", cost: 0.0312 }, { kind: "done", text: "It adds totals." }];
      await page.route("**/api/guide/ask", (r) => r.fulfill({ contentType: "text/event-stream", body: events.map((e) => `data: ${JSON.stringify(e)}\n\n`).join("") }));
      await page.reload(); // the overview asks by itself
      await expect(page.locator(".guide-cost").first()).toHaveText("$0.031");
      await look(page, ".ide-right", "cost");
      await page.locator(".ide-right").getByRole("button", { name: "Settings", exact: true }).click();
      await page.getByRole("button", { name: "Model for the overview: thorough" }).click();
      await page.locator(".qo-row").first().click();
      await page.getByRole("button", { name: "Model for explanations and questions: fast" }).click();
      await page.locator(".qo-row").nth(2).click();
      await look(page, ".ide-right", "settings-many-models");
      await page.getByRole("button", { name: "Model for the overview: thorough" }).click();
      await page.locator(".qo-row").first().waitFor();
      await look(page, ".qo", "models");
    });

    test("who is working", async ({ app, review: page }) => {
      const by = { provider: "The gateway of the company", model: "some-vendor/a-model-with-a-long-name-preview" };
      const full = `${by.provider} · ${by.model}`;
      const all = ((await (await app.api("GET", "/api/comments")).json()) as { kind: string }[]).map((c) => ({ ...c, headSha: "earlier" }));
      await page.route("**/api/comments", (r) => r.fulfill({ json: all }));
      await page.route("**/api/guide/who?*", (r) => r.fulfill({ json: by }));
      await page.route("**/api/comments/check", () => {}); // it never ends
      await page.route("**/api/report/translation", (r) => (r.request().method() === "POST" ? undefined : r.fulfill({ json: { language: "uk", markdown: "", bodies: {}, missing: 2 } })));
      // An answer that stays on its way: the body of a mocked route always ends.
      await page.addInitScript((by) => {
        const real = window.fetch;
        window.fetch = async (url, init) => {
          if (!String(url).endsWith("/api/guide/ask")) return real(url, init);
          const q = JSON.parse(String(init?.body)) as { kind: string; cachedOnly?: boolean };
          const events = q.cachedOnly ? [{ kind: "none" }] : [{ kind: "by", by }, q.kind === "overview" ? { kind: "text", text: "It adds totals." } : { kind: "tool", tool: "callers" }];
          const body = new ReadableStream({
            start(c) {
              for (const e of events) c.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(e)}\n\n`));
              if (q.cachedOnly) c.close();
            },
          });
          return new Response(body);
        };
      }, by);
      await page.reload();
      await expect(page.locator(".guide-wait").first()).toHaveText(`Writing… ${full}`);
      await page.locator(".look").first().getByRole("button", { name: "Look", exact: true }).click();
      await expect(page.locator(".look .guide-wait")).toHaveText(`Looking for callers… ${full}`);
      await look(page, ".ide-right", "who is working");
      await page.locator(".bottom-tabs .tab", { hasText: "Comments" }).click();
      await expect(page.locator(".cp-news .guide-by")).toHaveText(full);
      await look(page, ".ide-bottom", "who checks the comments");
      await page.locator(".bottom-tabs .tab", { hasText: "Report" }).click();
      await page.getByRole("button", { name: "Translate", exact: true }).click();
      await expect(page.locator(".report-note .guide-by")).toHaveText(full);
      await look(page, ".ide-bottom", "who translates the report");
    });

    test("usages", async ({ review: page }) => {
      await page.locator(`.tree-file[title="${CHECKOUT}"]`).click();
      await page.locator(".cm-line", { hasText: "func ValidateAndCalculateTotals" }).locator("span", { hasText: /^ValidateAndCalculateTotals$/ }).first().click();
      await page.keyboard.press("u");
      await page.locator(".usages .test-code").waitFor();
      await look(page, ".usages", "usages");
    });

    test("implementations of an interface", async ({ review: page }) => {
      await page.keyboard.press("ControlOrMeta+p");
      await page.locator(".qo input").fill("internal/domain/ledger/ledger.go:16");
      await page.locator(".qo-row").first().waitFor();
      await page.keyboard.press("Enter");
      await page.locator(".cm-impl-mark").first().waitFor();
      await clickWord(page, "return d.Ledger.Book", "Book");
      await page.locator(".pick-bar").getByRole("button", { name: "Implementations", exact: true }).waitFor();
      await look(page, ".ide-center", "interface");
      await page.keyboard.press("i");
      await page.locator(".usages .qo-row").first().waitFor();
      await look(page, ".usages", "implementations");
    });

    test("windows over the review", async ({ review: page }) => {
      await page.keyboard.press("F1");
      await look(page, ".key-help", "keys");
      await page.keyboard.press("Escape");
      await page.keyboard.press("Control+p");
      await page.keyboard.type("checkout");
      await look(page, ".qo", "quick open");
      await page.locator(".qo input").fill("/home/colleague/work/shop/internal/application/checkout/checkout.go:12");
      await look(page, ".qo", "quick open with a pasted path");
      await page.locator(".qo input").fill("totals");
      await page.locator(".qo-symbol").first().waitFor();
      await look(page, ".qo", "quick open with functions");
      await page.keyboard.press("Escape");
      await page.locator(".routes-title button").click();
      await page.locator(".modules-head").waitFor();
      await page.waitForTimeout(300);
      await look(page, ".qo-backdrop > *", "modules");
      const row = page.locator(".module-row").first();
      await row.click();
      await look(page, ".qo-backdrop > *", "a module");
    });
  });
}

test("every row of the sidebar starts at the same column", async ({ review: page }) => {
  // The arrows of folded parts and of routes are in one column, whatever is in between.
  const left = (selector: string) => page.locator(selector).evaluateAll((all) => [...new Set(all.map((e) => Math.round(e.getBoundingClientRect().left)))]);
  expect(await left(".route-tree .tree-dir > .caret")).toEqual(await left(".route-tree .route-row.entry > .caret"));
});
