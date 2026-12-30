import type { Review } from "../types";

type Compared = Pick<Review, "headRef" | "baseRef" | "head" | "mergeBase" | "commit" | "worktree" | "uncommitted">;

/** The commits of the review. That of uncommitted changes has a name nobody else knows. */
export function comparedText(r: Compared): string {
  const from = r.mergeBase.slice(0, 7);
  if (!r.uncommitted) return `${from}..${r.head.slice(0, 7)}`;
  return r.commit === r.mergeBase ? `${from} + uncommitted` : `${from}..${r.commit.slice(0, 7)} + uncommitted`;
}

/** Why a review has no files, and what to do about it. */
export function emptyText(r: Compared): { why: string; then: string } {
  const look = "Change a file, and this page will offer to show it.";
  if (r.head !== r.mergeBase) return { why: `The commits of ${r.headRef} change no files, compared with ${r.baseRef}.`, then: r.worktree ? look : "" };
  if (r.worktree && r.baseRef === "HEAD") return { why: "Everything is committed.", then: `${look} Without --uncommitted, rabbithole shows the whole branch.` };
  if (r.worktree) return { why: `${r.headRef} has no commits that are not in ${r.baseRef}, and there is nothing uncommitted.`, then: look };
  return { why: `${r.headRef} has no commits that are not in ${r.baseRef}.`, then: "A range shows commits only. To see changes you have not committed, start rabbithole without one." };
}
