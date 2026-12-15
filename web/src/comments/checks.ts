import type { Comment, CommentCheck } from "../types";

/** Comments of an earlier version nobody has looked at again yet; notes ask for nothing. */
export const unchecked = (comments: Comment[], head: string) => comments.filter((c) => c.headSha !== head && !c.settled && !c.check && c.kind !== "note");

export const STATUS: Record<CommentCheck["status"], string> = { fixed: "Fixed", partly: "Partly fixed", open: "Not fixed", gone: "Code is gone" };

/** Whether the guide proposes to settle a comment, and the reviewer has not decided yet. */
export const toConfirm = (c: Comment) => !c.settled && !!c.check && c.check.status !== "open";

/** Comments by what is left to do: proposals to settle first. */
export function byState(comments: Comment[]): { proposed: Comment[]; current: Comment[]; changed: Comment[]; settled: Comment[] } {
  const out = { proposed: [] as Comment[], current: [] as Comment[], changed: [] as Comment[], settled: [] as Comment[] };
  for (const c of comments) {
    if (c.settled) out.settled.push(c);
    else if (toConfirm(c)) out.proposed.push(c);
    else if (c.outdated) out.changed.push(c);
    else out.current.push(c);
  }
  return out;
}
