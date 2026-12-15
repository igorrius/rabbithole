/** One level of the dive: a place and how it was reached. */
export interface Frame {
  path: string;
  /** New-side line of the cursor; 0 means "wherever the file opens". */
  line: number;
  /** 1-based byte column; the line start when missing. */
  col?: number;
  label: string;
  /** The line the level was opened for, once the cursor has moved away from it. */
  home?: number;
  /** Lines that must be visible even when they are outside the diff hunks. */
  range?: { from: number; to: number };
}

export interface Nav {
  /** The dive: the last frame is the current place. */
  stack: Frame[];
  /** Levels left by going up, the closest one first. */
  future: Frame[];
}

export type NavAction =
  | { type: "reset"; frames: Frame[] }
  | { type: "restore"; nav: Nav }
  | { type: "push"; frame: Frame }
  | { type: "forward" }
  | { type: "to"; index: number }
  | { type: "cursor"; line: number; col: number };

/** Whether two frames are one level: the same place, or the same declaration around it. */
function sameLevel(a: Frame, b: Frame): boolean {
  if (a.path !== b.path) return false;
  if ((a.home ?? a.line) === (b.home ?? b.line)) return true;
  return !!a.range && !!b.range && a.range.from === b.range.from && a.range.to === b.range.to;
}

/** A path without circles, for paths that were saved with them. */
export function unrolled(frames: Frame[]): Frame[] {
  return frames.reduce<Nav>((nav, frame) => navReducer(nav, { type: "push", frame }), { stack: [], future: [] }).stack;
}

const MOST_LEVELS = 4;

/** Which levels of a path to show; null stands for the folded middle. */
export function shownLevels(count: number): (number | null)[] {
  const all = Array.from({ length: count }, (_, i) => i);
  return count <= MOST_LEVELS ? all : [0, null, ...all.slice(-2)];
}

/**
 * Going up keeps the way down, until a new dive or another file replaces it.
 * Every level is in the path once: diving to one that is there already goes back up to it.
 */
export function navReducer(nav: Nav, a: NavAction): Nav {
  const { stack, future } = nav;
  const top = stack[stack.length - 1];
  switch (a.type) {
    case "reset":
      return { stack: a.frames, future: [] };
    case "restore":
      return a.nav;
    case "push": {
      const i = stack.findIndex((f) => sameLevel(f, a.frame));
      if (i < 0) return { stack: [...stack, a.frame], future: [] };
      if (i === stack.length - 1 && top.line === a.frame.line) return nav;
      return { stack: [...stack.slice(0, i), a.frame], future: [...stack.slice(i + 1), ...future] };
    }
    case "forward":
      return future.length > 0 ? { stack: [...stack, future[0]], future: future.slice(1) } : nav;
    case "to":
      return a.index >= stack.length - 1 ? nav : { stack: stack.slice(0, a.index + 1), future: [...stack.slice(a.index + 1), ...future] };
    case "cursor":
      return !top || (top.line === a.line && (top.col ?? 1) === a.col) ? nav : { stack: [...stack.slice(0, -1), { ...top, home: top.home ?? top.line, line: a.line, col: a.col }], future };
  }
}
