import type { EditorView } from "@codemirror/view";

/** A correction in progress: the position being held and its height on screen. */
interface Hold {
  pos: number;
  top: number;
}
const holds = new WeakMap<EditorView, Hold>();

/** What readers scroll with besides the wheel; also a click, after which the code must stay under the mouse. */
const MOVES = ["wheel", "mousedown", "touchstart", "keydown"] as const;
const SCROLL_KEYS = new Set(["PageUp", "PageDown", "Home", "End", "ArrowUp", "ArrowDown", " "]);
const watched = new WeakSet<EditorView>();

/** The reader's own scrolling wins over a correction in progress. */
function watch(view: EditorView) {
  if (watched.has(view)) return;
  watched.add(view);
  for (const type of MOVES)
    view.scrollDOM.addEventListener(
      type,
      (e) => {
        if (e.type !== "keydown" || SCROLL_KEYS.has((e as KeyboardEvent).key)) releaseScroll(view);
      },
      { capture: true, passive: true },
    );
}

/** Stops correcting the scroll position, e.g. because the reader jumps elsewhere. */
export function releaseScroll(view: EditorView) {
  holds.delete(view);
}

/** Scrolls on purpose: a correction in progress goes on from the new place instead of taking the scrolling back. */
export function scrollHeld(view: EditorView, dy: number) {
  const { scrollDOM } = view;
  const before = scrollDOM.scrollTop;
  scrollDOM.scrollBy({ top: dy, behavior: "instant" });
  const hold = holds.get(view);
  if (hold) hold.top -= scrollDOM.scrollTop - before; // less than asked for at the end of the file
}

/**
 * Runs an update that inserts lines or widgets and keeps the line being read at
 * the same height on screen: the cursor line if it is visible, else the first
 * visible line. run returns where an old position ended up.
 */
export function holdScroll(view: EditorView, run: () => (pos: number) => number) {
  const scroller = view.scrollDOM;
  const box = scroller.getBoundingClientRect();
  const top = (pos: number) => view.coordsAtPos(pos)?.top;
  const head = view.state.selection.main.head;
  const headTop = top(head);
  const visible = headTop !== undefined && headTop >= box.top && headTop < box.bottom;
  // An unfinished correction knows the true height better than the current screen.
  const running = holds.get(view);
  const pos = running?.pos ?? (visible ? head : view.lineBlockAtHeight(box.top - view.documentTop).from);
  const before = running?.top ?? (visible ? headTop : top(pos));

  const after = run()(pos);
  if (before === undefined) return;

  // Widgets render after the update and change height, so correct for a few frames.
  const hold: Hold = { pos: after, top: before };
  holds.set(view, hold);
  let frames = 8;
  const correct = () => {
    if (holds.get(view) !== hold || !view.dom.isConnected) return;
    view.requestMeasure({
      read: () => top(after) ?? view.documentTop + view.lineBlockAt(after).top,
      write: (now) => {
        if (holds.get(view) !== hold) return;
        if (Math.abs(now - hold.top) >= 1) scroller.scrollTop += now - hold.top;
        if (--frames > 0) requestAnimationFrame(correct);
        else holds.delete(view);
      },
    });
  };
  watch(view);
  correct();
}
