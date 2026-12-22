import { describe, expect, it } from "vitest";
import { createBridge, forEditor } from "./bridge";

const EDITOR = "vscode-webview://0abc-12";

/** A window inside another one. */
function framed() {
  const handlers: Record<string, ((e: unknown) => void)[]> = {};
  const sent: { message: Record<string, unknown>; to: string }[] = [];
  const parent = { postMessage: (message: Record<string, unknown>, to: string) => sent.push({ message, to }) };
  const win = { parent, addEventListener: (t: string, f: (e: unknown) => void) => (handlers[t] ??= []).push(f) };
  const receive = (data: unknown, origin = EDITOR, source: unknown = parent) => handlers.message.forEach((f) => f({ data, origin, source }));
  const light: boolean[] = [];
  return { bridge: createBridge(win as unknown as Window, (l) => light.push(l)), sent, receive, light };
}

const press = (key: string, more: Partial<KeyboardEvent> = {}) => ({ key, code: "", keyCode: 0, ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, defaultPrevented: false, isComposing: false, ...more });

describe("bridge", () => {
  it("is silent until the editor says hello", () => {
    const { bridge, sent, receive } = framed();
    let told = 0;
    bridge.subscribe(() => told++);
    bridge.open({ path: "a.go", line: 3 }, "abc");
    expect([bridge.connected(), sent.length]).toEqual([false, 0]);
    receive({ rabbithole: "hello" });
    receive({ rabbithole: "hello" });
    expect([bridge.connected(), told]).toEqual([true, 1]);
    bridge.open({ path: "a.go", line: 3 }, "abc");
    expect(sent.at(-1)).toEqual({ message: { rabbithole: "open", path: "a.go", line: 3, head: "abc" }, to: EDITOR });
  });

  it("tells whether the editor is light", () => {
    const { receive, light } = framed();
    receive({ rabbithole: "hello", light: false });
    receive({ rabbithole: "hello", light: true });
    expect(light).toEqual([false, true]);
  });

  it("does not listen to websites and other windows", () => {
    const { bridge, sent, receive } = framed();
    receive({ rabbithole: "hello" }, "https://example.com");
    receive({ rabbithole: "hello" }, "vscode-webview://x.example.com/");
    receive({ rabbithole: "hello" }, EDITOR, {});
    expect([bridge.connected(), sent.length]).toEqual([false, 0]);
  });

  it("copies and saves through the editor, whose frames may not", async () => {
    const { bridge, sent, receive } = framed();
    receive({ rabbithole: "hello" });
    await bridge.copy("a.go:1");
    expect(sent.at(-1)?.message).toEqual({ rabbithole: "copy", text: "a.go:1" });
    expect(bridge.save("review.md", "# Review")).toBe(true);
    expect(sent.at(-1)?.message).toEqual({ rabbithole: "save", name: "review.md", text: "# Review" });
    expect(framed().bridge.save("review.md", "")).toBe(false);
  });

  it("keeps the last place until the review can show it", () => {
    const { bridge, receive } = framed();
    const shown: unknown[] = [];
    receive({ rabbithole: "hello" });
    receive({ rabbithole: "show", path: "a.go", line: 1 });
    receive({ rabbithole: "show", path: "b.go", line: 2 });
    receive({ rabbithole: "show", path: 5, line: 2 });
    bridge.onShow((s) => shown.push(s));
    receive({ rabbithole: "show", path: "c.go", line: 0 });
    expect(shown).toEqual([{ path: "b.go", line: 2 }, { path: "c.go", line: 0 }]);
  });
});

describe("forEditor", () => {
  it("passes on combinations and function keys the page has not used", () => {
    expect(forEditor(press("P", { ctrlKey: true, shiftKey: true, code: "KeyP" }))).toBe(true);
    expect(forEditor(press("Tab", { ctrlKey: true }))).toBe(true);
    expect(forEditor(press("F5"))).toBe(true);
    expect(forEditor(press("P", { ctrlKey: true, defaultPrevented: true }))).toBe(false);
  });
  it("keeps typing, copying and moving", () => {
    expect(forEditor(press("a"))).toBe(false);
    expect(forEditor(press("Control", { ctrlKey: true }))).toBe(false);
    expect(forEditor(press("c", { ctrlKey: true, code: "KeyC" }))).toBe(false);
    expect(forEditor(press("с", { ctrlKey: true, code: "KeyC" }))).toBe(false); // Cyrillic
    expect(forEditor(press("ArrowLeft", { ctrlKey: true }))).toBe(false);
    expect(forEditor(press("€", { ctrlKey: true, altKey: true, code: "KeyE" }))).toBe(false);
  });
});
