/** One level of the dive: a place and how it was reached. */
export interface Frame {
  path: string;
  /** New-side line of the cursor; 0 means "wherever the file opens". */
  line: number;
  /** 1-based byte column; the line start when missing. */
  col?: number;
  label: string;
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

/** Going up keeps the way down, until a new dive or another file replaces it. */
export function navReducer(nav: Nav, a: NavAction): Nav {
  const { stack, future } = nav;
  const top = stack[stack.length - 1];
  switch (a.type) {
    case "reset":
      return { stack: a.frames, future: [] };
    case "restore":
      return a.nav;
    case "push":
      return top && top.path === a.frame.path && top.line === a.frame.line ? nav : { stack: [...stack, a.frame], future: [] };
    case "forward":
      return future.length > 0 ? { stack: [...stack, future[0]], future: future.slice(1) } : nav;
    case "to":
      return a.index >= stack.length - 1 ? nav : { stack: stack.slice(0, a.index + 1), future: [...stack.slice(a.index + 1), ...future] };
    case "cursor":
      return !top || (top.line === a.line && (top.col ?? 1) === a.col) ? nav : { stack: [...stack.slice(0, -1), { ...top, line: a.line, col: a.col }], future };
  }
}
