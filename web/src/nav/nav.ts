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

export type NavAction =
  | { type: "reset"; frames: Frame[] }
  | { type: "push"; frame: Frame }
  | { type: "back" }
  | { type: "to"; index: number }
  | { type: "cursor"; line: number; col: number };

/** The dive stack: the last frame is the current place, "back" goes one level up. */
export function navReducer(stack: Frame[], a: NavAction): Frame[] {
  const top = stack[stack.length - 1];
  switch (a.type) {
    case "reset":
      return a.frames;
    case "push":
      return top && top.path === a.frame.path && top.line === a.frame.line ? stack : [...stack, a.frame];
    case "back":
      return stack.length > 1 ? stack.slice(0, -1) : stack;
    case "to":
      return a.index >= stack.length - 1 ? stack : stack.slice(0, a.index + 1);
    case "cursor":
      return !top || (top.line === a.line && (top.col ?? 1) === a.col) ? stack : [...stack.slice(0, -1), { ...top, line: a.line, col: a.col }];
  }
}
