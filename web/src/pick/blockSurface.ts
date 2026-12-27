import { EditorView } from "@codemirror/view";
import { scrollHeld } from "../diff/steady";
import { lineSpans, type Fragment, type Spot, type Surface } from "./fragment";
import { offsetsOf, spotAt } from "./textPlace";

const NAME = "picked"; // see ::highlight(picked) in theme.css

/** The text node and offset in it for an offset in the whole text. */
function nodeAt(root: Node, offset: number): [Node, number] | null {
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let n = walk.nextNode(); n; n = walk.nextNode()) {
    const { length } = n.textContent ?? "";
    if (offset <= length) return [n, offset];
    offset -= length;
  }
  return null;
}

function rangesOf(pre: HTMLElement, text: string, firstLine: number, f: Fragment): Range[] {
  return lineSpans(f).flatMap((s) => {
    const o = offsetsOf(text, firstLine, s);
    const [a, b] = o ? [nodeAt(pre, o[0]), nodeAt(pre, o[1])] : [null, null];
    if (!a || !b) return [];
    const r = document.createRange();
    r.setStart(...a);
    r.setEnd(...b);
    return [r];
  });
}

/** Where the text ends in the row of a rectangle. */
function textEnd(pre: HTMLElement, row: DOMRect): number | null {
  const all = document.createRange();
  all.selectNodeContents(pre);
  const ends = [...all.getClientRects()].filter((r) => r.width > 0 && r.top < row.bottom - 2 && r.bottom > row.top + 2 && r.width < pre.clientWidth - 1).map((r) => r.right);
  return ends.length ? Math.max(...ends) : null;
}

/** Whether the mouse is on the text of a row and not in the space around it. */
export function onText(pre: HTMLElement, e: { clientX: number; clientY: number }): boolean {
  const all = document.createRange();
  all.selectNodeContents(pre);
  return [...all.getClientRects()].some((r) => r.width > 0 && r.width < pre.clientWidth - 1 && e.clientX >= r.left - 2 && e.clientX <= r.right + 2 && e.clientY >= r.top - 2 && e.clientY <= r.bottom + 2);
}

/** Code shown in a <pre>. The highlight does not touch its elements, so nothing in it moves. */
export function blockSurface(pre: HTMLElement, text: string, path: string, firstLine: number, from: number): Surface {
  return {
    path,
    from,
    mark: (f) => {
      if (typeof Highlight === "undefined" || !CSS.highlights) return; // only less visible
      if (f && pre.isConnected) CSS.highlights.set(NAME, new Highlight(...rangesOf(pre, text, firstLine, f)));
      else CSS.highlights.delete(NAME);
    },
    rect: (f) => {
      const rows = pre.isConnected ? rangesOf(pre, text, firstLine, f).flatMap((x) => [...x.getClientRects()]) : [];
      const box = pre.getBoundingClientRect();
      const area = (pre.closest(".cm-scroller") ?? pre).getBoundingClientRect();
      const seen = rows.filter((r) => r.bottom > box.top && r.top < box.bottom); // the block may scroll by itself
      if (!seen.length) return null;
      const r = rows[0];
      const begins = seen[0] === r;
      const top = Math.max(box.top, seen[0].top);
      const last = Math.min(box.bottom, Math.max(...seen.map((x) => x.bottom)));
      if (last <= area.top || top >= area.bottom) return null;
      const right = box.left + pre.clientWidth;
      const end = (row: DOMRect) => Math.min(right, textEnd(pre, row) ?? right);
      return { x: seen[0].left, top: begins ? r.top : top, bottom: seen[0].bottom, end: end(seen[0]), begins, last, widest: Math.max(...seen.map(end)), right, area: { top: area.top, bottom: area.bottom } };
    },
    scrollBy: (dy) => {
      const editor = pre.closest<HTMLElement>(".cm-editor"); // an element inside it is not enough to find it
      const view = editor && EditorView.findFromDOM(editor);
      if (view) scrollHeld(view, dy);
    },
    holds: (e, f) => {
      if (!(e.target instanceof Node) || !pre.contains(e.target)) return false;
      const rows = rangesOf(pre, text, firstLine, f).flatMap((x) => [...x.getClientRects()]);
      return rows.some((r) => e.clientY >= r.top - 2 && e.clientY <= r.bottom + 2);
    },
  };
}

/** How far a place is from the start of the text, or null if it is not in the <pre>. */
function offsetIn(pre: HTMLElement, node: Node, at: number): number | null {
  if (!pre.contains(node)) return null;
  const before = document.createRange();
  before.setStart(pre, 0);
  before.setEnd(node, at);
  return before.toString().length;
}

/** What is selected in the <pre>, or where the click was. */
export function selectionIn(pre: HTMLElement, text: string, firstLine: number): [Spot, Spot] | null {
  const sel = window.getSelection();
  if (!sel?.rangeCount) return null;
  const r = sel.getRangeAt(0);
  const from = offsetIn(pre, r.startContainer, r.startOffset);
  const to = offsetIn(pre, r.endContainer, r.endOffset);
  return from === null || to === null ? null : [spotAt(text, firstLine, from), spotAt(text, firstLine, to)];
}

/** A place on the screen. */
export interface Point {
  x: number;
  y: number;
}

/** The same from where the button went down and up: an editor that gets the focus with the click takes the selection away. */
export function betweenPoints(pre: HTMLElement, text: string, firstLine: number, down: Point, up: Point): [Spot, Spot] | null {
  const offset = ({ x, y }: Point) => {
    if (document.caretPositionFromPoint) {
      const p = document.caretPositionFromPoint(x, y);
      return p && offsetIn(pre, p.offsetNode, p.offset);
    }
    const r = document.caretRangeFromPoint?.(x, y); // older browsers
    return r ? offsetIn(pre, r.startContainer, r.startOffset) : null;
  };
  const [a, b] = [offset(down), offset(up)];
  return a === null || b === null ? null : [spotAt(text, firstLine, Math.min(a, b)), spotAt(text, firstLine, Math.max(a, b))];
}
