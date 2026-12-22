import { randomBytes } from "node:crypto";

const escape = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

/** What the page and the panel say to the extension. */
export type FromPage =
  | { rabbithole: "open"; path: string; line: number; head: string }
  | { rabbithole: "copy"; text: string }
  | { rabbithole: "save"; name: string; text: string }
  | { rabbithole: "link"; url: string }
  | { rabbithole: "again" }
  | { rabbithole: "log" };

/** Checks a message, which comes from a page and not from us. */
export function read(m: unknown): FromPage | null {
  const x = m as Record<string, unknown> | null;
  if (x?.rabbithole === "again" || x?.rabbithole === "log") return { rabbithole: x.rabbithole };
  if (x?.rabbithole === "copy" && typeof x.text === "string") return { rabbithole: "copy", text: x.text };
  if (x?.rabbithole === "save" && typeof x.name === "string" && typeof x.text === "string") return { rabbithole: "save", name: x.name, text: x.text };
  if (x?.rabbithole === "link" && typeof x.url === "string" && /^https?:\/\//.test(x.url)) return { rabbithole: "link", url: x.url };
  if (x?.rabbithole === "open" && typeof x.path === "string" && Number.isInteger(x.line) && typeof x.head === "string") return { rabbithole: "open", path: x.path, line: x.line as number, head: x.head };
  return null;
}

// Runs in the panel, between the extension and the page, whose half is web/src/editor/bridge.ts.
// The page is another site, so its keys do not reach the editor by themselves.
const SCRIPT = `
const editor = acquireVsCodeApi();
const frame = document.querySelector("iframe");
const origin = frame.dataset.origin;
let ready = false, waiting = null, hello;
const light = () => /vscode-(light|high-contrast-light)/.test(document.body.className);
const send = (m) => frame.contentWindow.postMessage(m, origin);
function greet() {
  clearInterval(hello);
  ready = false;
  let left = 100;
  hello = setInterval(() => (left-- > 0 ? send({ rabbithole: "hello", light: light() }) : clearInterval(hello)), 100);
}
frame.addEventListener("load", greet);
new MutationObserver(() => ready && send({ rabbithole: "hello", light: light() })).observe(document.body, { attributes: true, attributeFilter: ["class"] });
// Seen once it has the colors of the editor; an old page never says that it has.
const appear = () => (frame.style.opacity = 1);
setTimeout(appear, 3000);
window.addEventListener("focus", () => setTimeout(() => frame.focus()));
window.addEventListener("message", (e) => {
  const m = e.data;
  if (e.source !== frame.contentWindow) {
    if (!m || m.rabbithole !== "show") return;
    if (ready) send(m); else waiting = m;
    return;
  }
  if (e.origin !== origin || !m) return;
  if (m.rabbithole === "ready") {
    clearInterval(hello);
    ready = true;
    appear();
    if (waiting) send(waiting);
    waiting = null;
  } else if (m.rabbithole === "key") {
    const { key, code, keyCode, ctrlKey, metaKey, shiftKey, altKey } = m;
    window.dispatchEvent(new KeyboardEvent("keydown", { key, code, keyCode, ctrlKey, metaKey, shiftKey, altKey, bubbles: true, cancelable: true }));
  } else if (["open", "copy", "save", "link"].includes(m.rabbithole)) editor.postMessage(m);
});
`;

const page = (csp: string, style: string, body: string, script: string) => {
  const nonce = randomBytes(16).toString("hex");
  return `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'nonce-${nonce}'; script-src 'nonce-${nonce}'; ${csp}">
<style nonce="${nonce}">${style}</style>
<body>${body}
<script nonce="${nonce}">${script}</script>
</body>
</html>`;
};

/** The review: its page fills the panel. */
export function review(url: string): string {
  const { origin } = new URL(url);
  return page(
    `frame-src ${origin}`,
    "html, body { height: 100%; margin: 0; padding: 0; overflow: hidden; } iframe { display: block; width: 100%; height: 100%; border: 0; opacity: 0; }",
    `<iframe title="rabbithole" data-origin="${escape(origin)}" src="${escape(url)}"></iframe>`,
    SCRIPT,
  );
}

/** Instead of a page that does not answer any more. */
export function ended(why: string): string {
  return page(
    "",
    "body { padding: 2em; } button { margin-right: 8px; padding: 6px 14px; color: var(--vscode-button-foreground); background: var(--vscode-button-background); border: 0; cursor: pointer; }",
    `<h2>rabbithole has stopped</h2><p>${escape(why)}</p><p>Comments and your place in the review are kept.</p><button data-say="again">Start again</button><button data-say="log">Show the log</button>`,
    `const editor = acquireVsCodeApi();
for (const b of document.querySelectorAll("button")) b.addEventListener("click", () => editor.postMessage({ rabbithole: b.dataset.say }));`,
  );
}
