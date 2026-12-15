/** A piece of code on the screen. */
export interface PieceRect {
  /** Where the piece starts. */
  x: number;
  /** The first line. */
  top: number;
  bottom: number;
  /** Where the text of the first line ends. */
  end: number;
  /** Whether the first line is on the screen. */
  begins: boolean;
  /** The bottom of the last line. */
  last: number;
  /** Where the longest line on the screen ends. */
  widest: number;
  /** Where the area with the code ends. */
  right: number;
  /** The part of the window in which the code is visible. */
  area: { top: number; bottom: number };
}

interface Size {
  w: number;
  h: number;
}

type Place = { left: number; top: number };

const GAP = 4;
const MARGIN = 8;

const inside = (left: number, size: Size, win: Size) => Math.max(4, Math.min(left, win.w - size.w - 8));

/** A place for the question that covers nothing of the piece: below, above or beside it. */
function free(at: PieceRect, size: Size, win: Size): Place | null {
  const below = at.last + GAP;
  const above = at.top - size.h - GAP;
  if (below + size.h <= win.h - 4) return { left: inside(at.x, size, win), top: below };
  if (above >= 4) return { left: inside(at.x, size, win), top: above };
  if (at.widest + 12 + size.w <= at.right - 8) return { left: at.widest + 12, top: Math.max(at.area.top, Math.min(at.top, win.h - size.h - 4)) };
  return null;
}

/**
 * The actions stand in the free space beside the first line, so they cover none of the code.
 * The question needs more room and keeps clear of the whole piece; only a piece
 * that fills the screen is covered, at its end.
 */
export function placeBar(at: PieceRect, size: Size, win: Size, asking: boolean): Place | null {
  if (asking) return free(at, size, win) ?? { left: inside(at.right - size.w - 8, size, win), top: Math.max(4, win.h - size.h - 4) };
  if (!at.begins) return null;
  if (at.end + 12 + size.w <= at.right - 8) return { left: at.end + 12, top: Math.round((at.top + at.bottom - size.h) / 2) };
  const above = at.top - size.h - 2;
  return { left: inside(at.right - size.w - 8, size, win), top: above >= 4 ? above : at.bottom + 2 };
}

/** How far to scroll so that the whole piece is visible with the question below it; 0 if it already is, or cannot be. */
export function scrollFor(at: PieceRect, size: Size, win: Size): number {
  const { top, bottom } = at.area;
  if (at.top >= top && at.last <= bottom && free(at, size, win)) return 0;
  const end = Math.min(bottom, win.h - size.h - MARGIN);
  if (at.last - at.top > end - top - MARGIN) return 0;
  return at.top < top ? at.top - top - MARGIN : at.last - end;
}
