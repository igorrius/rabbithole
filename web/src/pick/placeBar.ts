/** The first line of a piece of code on the screen. */
export interface LineRect {
  /** Where the piece starts. */
  x: number;
  top: number;
  bottom: number;
  /** Where the text of the line ends. */
  end: number;
  /** Where the area with the code ends. */
  right: number;
}

/**
 * The actions stand in the free space beside the code, so they cover none of it.
 * The question needs more room and opens below.
 */
export function placeBar(at: LineRect, size: { w: number; h: number }, win: { w: number; h: number }, asking: boolean): { left: number; top: number } {
  const inside = (left: number) => Math.max(4, Math.min(left, win.w - size.w - 8));
  if (asking) {
    const below = at.bottom + 4;
    return { left: inside(at.x), top: below + size.h <= win.h - 4 ? below : Math.max(4, at.top - size.h - 4) };
  }
  if (at.end + 12 + size.w <= at.right - 8) return { left: at.end + 12, top: Math.round((at.top + at.bottom - size.h) / 2) };
  const above = at.top - size.h - 2;
  return { left: inside(at.right - size.w - 8), top: above >= 4 ? above : at.bottom + 2 };
}
