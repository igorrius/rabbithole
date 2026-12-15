type Reviewed = Record<string, boolean>;

/** The mark of a file in the tree; hunks are the IDs of its changes. */
export function fileMark(hunks: string[], reviewed: Reviewed): { state: "none" | "part" | "done"; text: string } {
  const done = hunks.filter((h) => reviewed[h]).length;
  if (done === 0) return { state: "none", text: "●" };
  return done === hunks.length ? { state: "done", text: "✓" } : { state: "part", text: `${done}/${hunks.length}` };
}

/** What to change to mark the whole file reviewed, or to take that back when it already is. */
export function toggleFile(hunks: string[], reviewed: Reviewed): { ids: string[]; on: boolean } {
  const left = hunks.filter((h) => !reviewed[h]);
  return left.length > 0 ? { ids: left, on: true } : { ids: hunks, on: false };
}
