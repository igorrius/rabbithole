import type { EditorView } from "@codemirror/view";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { holdScroll, scrollHeld } from "./steady";

/** An editor with one line at a height in the file, below notes that may grow. */
function editor(line: number, most = 1000) {
  const at = { line };
  let scrollTop = 0;
  const heard: Record<string, (e: Event) => void> = {};
  const scrollDOM = {
    get scrollTop() {
      return scrollTop;
    },
    set scrollTop(v: number) {
      scrollTop = Math.max(0, Math.min(most, v));
    },
    scrollBy: ({ top }: { top: number }) => void (scrollDOM.scrollTop += top),
    getBoundingClientRect: () => ({ top: 0, bottom: 500 }),
    addEventListener: (type: string, f: (e: Event) => void) => void (heard[type] = f),
  };
  const view = {
    scrollDOM,
    dom: { isConnected: true },
    state: { selection: { main: { head: 0 } } },
    coordsAtPos: () => ({ top: at.line - scrollTop }),
    requestMeasure: ({ read, write }: { read: () => number; write: (n: number) => void }) => write(read()),
  } as unknown as EditorView;
  const act = (type: string, key?: string) => heard[type]?.({ type, key } as unknown as Event);
  return { view, at, top: () => at.line - scrollTop, act };
}

describe("holdScroll", () => {
  let frames: (() => void)[] = [];
  const frame = () => frames.splice(0).forEach((f) => f());
  beforeEach(() => void vi.stubGlobal("requestAnimationFrame", (f: () => void) => frames.push(f)));
  afterEach(() => {
    frames = [];
    vi.unstubAllGlobals();
  });

  it("keeps the line in its place while notes above it grow", () => {
    const { view, at, top } = editor(300);
    holdScroll(view, () => (pos) => pos);
    at.line += 40;
    frame();
    expect(top()).toBe(300);
  });

  it("does not take scrolling on purpose back, and holds the line in its new place", () => {
    const { view, at, top } = editor(300);
    holdScroll(view, () => (pos) => pos);
    scrollHeld(view, 17);
    frame();
    expect(top()).toBe(283);
    at.line += 40;
    frame();
    expect(top()).toBe(283);
  });

  it.each([["wheel", ""], ["mousedown", ""], ["touchstart", ""], ["keydown", "PageDown"]])("leaves the place to the reader after a %s", (type, key) => {
    const { view, top, act } = editor(300);
    holdScroll(view, () => (pos) => pos);
    act(type, key);
    view.scrollDOM.scrollTop += 100;
    frame();
    expect(top()).toBe(200);
  });

  it("goes on while the reader presses a key that scrolls nothing", () => {
    const { view, at, top, act } = editor(300);
    holdScroll(view, () => (pos) => pos);
    act("keydown", "w");
    at.line += 40;
    frame();
    expect(top()).toBe(300);
  });

  it("counts only how far the file could scroll", () => {
    const { view, top } = editor(300, 10);
    holdScroll(view, () => (pos) => pos);
    scrollHeld(view, 17);
    frame();
    expect(top()).toBe(290);
  });
});
