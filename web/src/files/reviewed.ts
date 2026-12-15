import { buildTree, type TreeNode } from "./buildTree";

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

const inOrder = (nodes: TreeNode[]): string[] => nodes.flatMap((n) => (n.kind === "dir" ? inOrder(n.children) : [n.path]));

/** The file to go on with: the next one in the tree that is not reviewed, from the top again after the last. */
export function nextToReview(files: { path: string; hunks: string[] }[], from: string, reviewed: Reviewed): string | null {
  const left = new Set(files.filter((f) => f.hunks.length > 0 && fileMark(f.hunks, reviewed).state !== "done").map((f) => f.path));
  const all = inOrder(buildTree(files.map((f) => f.path)));
  const at = all.indexOf(from);
  return [...all.slice(at + 1), ...all.slice(0, Math.max(at, 0))].find((p) => left.has(p)) ?? null;
}
