import { expect, type Page } from "@playwright/test";

/**
 * Problems of the layout a person would notice, found by measuring instead of
 * comparing pictures: pictures differ between systems and fonts, these rules do not.
 */
export async function untidy(page: Page, selector: string): Promise<string[]> {
  return page.evaluate((selector) => {
    const root = document.querySelector<HTMLElement>(selector);
    if (!root) return [`${selector} is missing`];
    const out = new Set<string>();
    const box = root.getBoundingClientRect();
    const name = (e: Element) => `${e.tagName.toLowerCase()}${e.getAttribute("class") ? "." + e.getAttribute("class")!.trim().split(/\s+/).join(".") : ""} "${(e.textContent ?? "").trim().slice(0, 40)}"`;
    const inEditor = (e: Element) => !!e.closest(".cm-scroller") && !e.closest(".cm-context-widget, .cm-comment-widget");
    /** The part of a rectangle that is not cut off by a scrolling or clipping parent. */
    const visible = (e: Element, r: DOMRect) => {
      let { left, top, right, bottom } = r;
      for (let p = e.parentElement; p && p !== root.parentElement; p = p.parentElement) {
        if (getComputedStyle(p).overflowX === "visible" && getComputedStyle(p).overflowY === "visible") continue;
        const q = p.getBoundingClientRect();
        [left, top, right, bottom] = [Math.max(left, q.left), Math.max(top, q.top), Math.min(right, q.right), Math.min(bottom, q.bottom)];
      }
      return right - left > 1 && bottom - top > 1 ? { left, top, right, bottom } : null;
    };
    const shown = (e: Element) => {
      const s = getComputedStyle(e);
      return s.visibility !== "hidden" && s.opacity !== "0" && s.display !== "none";
    };

    // Text stays inside the panel and does not touch its edges.
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const e = n.parentElement!;
      if (!n.textContent?.trim() || !shown(e) || inEditor(e)) continue;
      const range = document.createRange();
      range.selectNodeContents(n);
      const scrolls = (() => {
        for (let p: Element | null = e; p && p !== root; p = p.parentElement) if (/auto|scroll/.test(getComputedStyle(p).overflowX) && p.scrollWidth > p.clientWidth) return true;
        return false;
      })();
      for (const r of range.getClientRects()) {
        const v = visible(e, r);
        if (!v) continue;
        if (v.left < box.left + 5 && !scrolls) out.add(`touches the left edge: ${name(e)}`);
        if (v.right > box.right - 3 && !scrolls && getComputedStyle(e).textOverflow !== "ellipsis") out.add(`touches the right edge: ${name(e)}`);
      }
    }
    // Nothing is wider than its place without saying so with an ellipsis or a scroll bar.
    for (const e of root.querySelectorAll<HTMLElement>("*")) {
      if (inEditor(e) || !shown(e) || e.clientWidth === 0 || e.getAttribute("role") === "separator") continue;
      const s = getComputedStyle(e);
      if (e.scrollWidth > e.clientWidth + 1 && s.overflowX !== "auto" && s.overflowX !== "scroll" && s.textOverflow !== "ellipsis" && s.display !== "inline")
        out.add(`content is cut off or sticks out: ${name(e)} ${e.scrollWidth} > ${e.clientWidth}`);
    }
    // Things to click do not lie on each other.
    /** A header that stays in place covers what is scrolled below it, as it should. */
    const pinned = (e: Element) => {
      for (let p: Element | null = e; p && p !== root; p = p.parentElement) if (getComputedStyle(p).position === "sticky") return p;
      return null;
    };
    const targets = [...root.querySelectorAll("button, a, input, select, textarea, [role=tab], .tab, .tree-row")].filter((e) => shown(e) && !inEditor(e) && getComputedStyle(e).display !== "inline"); // links in running text wrap
    const rects = targets.map((e) => visible(e, e.getBoundingClientRect()));
    targets.forEach((a, i) =>
      targets.slice(i + 1).forEach((b, k) => {
        const [p, q] = [rects[i], rects[i + 1 + k]];
        if (!p || !q || a.contains(b) || b.contains(a) || pinned(a) !== pinned(b)) return;
        const [w, h] = [Math.min(p.right, q.right) - Math.max(p.left, q.left), Math.min(p.bottom, q.bottom) - Math.max(p.top, q.top)];
        if (w > 1 && h > 1) out.add(`overlap: ${name(a)} and ${name(b)}`);
      }),
    );
    return [...out];
  }, selector);
}

export async function expectTidy(page: Page, selector: string, what: string): Promise<void> {
  expect.soft(await untidy(page, selector), what).toEqual([]);
}
