/**
 * The page inside an editor (the extension in /vscode). The editor says hello first; in a
 * browser nobody does, and nothing of this is seen. Its half is vscode/src/page.ts.
 */

/** A line of a file in the repository; 0 stands for the file as a whole. */
export interface Spot {
  path: string;
  line: number;
}

type Listener = () => void;

/** Only a view of the editor may talk to the page: a website that frames it is not one. */
const fromEditor = (origin: string) => /^vscode-webview:\/\/[\w-]+$/.test(origin);

/** Keys that text fields and the browser need themselves, with Ctrl or Cmd. */
const OWN = new Set(["a", "c", "v", "x", "z", "y"]);

type KeyPress = Pick<KeyboardEvent, "key" | "code" | "keyCode" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey" | "defaultPrevented" | "isComposing">;

/** Whether a key the page has no use for may mean something to the editor, as Ctrl+Shift+P does. */
export function forEditor(e: KeyPress): boolean {
  if (e.defaultPrevented || e.isComposing || ["Control", "Shift", "Alt", "Meta", "AltGraph"].includes(e.key)) return false;
  if (/^F\d+$/.test(e.key)) return true;
  const mod = e.ctrlKey || e.metaKey;
  if (mod && e.altKey && e.key.length === 1 && !/^[a-z0-9]$/i.test(e.key)) return false; // AltGr writes a character
  if (/^(Arrow|Home|End|Backspace|Delete|Enter)/.test(e.key)) return false;
  const letter = /^Key[A-Z]$/.test(e.code) ? e.code.slice(3).toLowerCase() : e.key.toLowerCase();
  return mod && !(OWN.has(letter) && !e.altKey && !e.shiftKey);
}

/** onLight tells whether the editor is light, at first and when that changes. */
export function createBridge(win: Window, onLight: (light: boolean) => void) {
  let origin = "";
  let wanted: Spot | null = null;
  let onShow: ((s: Spot) => void) | null = null;
  const listeners = new Set<Listener>();
  const post = (message: object) => win.parent.postMessage(message, origin);

  win.addEventListener("message", (e: MessageEvent) => {
    if (e.source !== win.parent || win.parent === win || !fromEditor(e.origin)) return;
    const m = e.data as { rabbithole?: string; path?: unknown; line?: unknown; light?: unknown } | null;
    if (m?.rabbithole === "hello") {
      const first = !origin;
      origin = e.origin;
      onLight(m.light === true);
      post({ rabbithole: "ready" });
      if (first) listeners.forEach((l) => l());
    } else if (m?.rabbithole === "show" && typeof m.path === "string" && typeof m.line === "number") {
      wanted = { path: m.path, line: m.line };
      deliver();
    }
  });
  // Last in line: what the page uses is its own.
  win.addEventListener("keydown", (e) => {
    if (!origin || !forEditor(e)) return;
    e.preventDefault();
    const { key, code, keyCode, ctrlKey, metaKey, shiftKey, altKey } = e;
    post({ rabbithole: "key", key, code, keyCode, ctrlKey, metaKey, shiftKey, altKey });
  });

  win.addEventListener("click", (e) => {
    const a = origin && !e.defaultPrevented && e.target instanceof Element && e.target.closest<HTMLAnchorElement>('a[target="_blank"]');
    if (!a) return;
    e.preventDefault();
    post({ rabbithole: "link", url: a.href });
  });

  function deliver() {
    if (!wanted || !onShow) return;
    const s = wanted;
    wanted = null;
    onShow(s);
  }

  return {
    connected: () => origin !== "",
    subscribe(l: Listener) {
      listeners.add(l);
      return () => void listeners.delete(l);
    },
    /** Opens a line in the editor; head is the commit it is counted in. */
    open: (s: Spot, head: string) => origin !== "" && post({ rabbithole: "open", ...s, head }),
    // Links, the clipboard and downloads are closed to a frame in the editor, so it does them for the page.
    copy: (text: string): Promise<void> => (origin ? Promise.resolve(post({ rabbithole: "copy", text })) : win.navigator.clipboard.writeText(text)),
    /** Whether the editor saves the file, after asking where. */
    save(name: string, text: string): boolean {
      if (origin) post({ rabbithole: "save", name, text });
      return origin !== "";
    },
    /** Who shows the places the editor asks for; one that was asked for earlier comes at once. */
    onShow(f: ((s: Spot) => void) | null) {
      onShow = f;
      deliver();
    },
  };
}

export type Bridge = ReturnType<typeof createBridge>;
