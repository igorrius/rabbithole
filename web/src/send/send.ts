import { toConfirm } from "../comments/checks";
import type { Comment, Outgoing, SendResult } from "../types";

/** What is chosen at first: not what is there already, and not what may not be meant for the author. */
export function chosenAtFirst(preview: Outgoing[], comments: Comment[]): Set<number> {
  const byId = new Map(comments.map((c) => [c.id, c]));
  return new Set(
    preview
      .filter(({ id }) => {
        const c = byId.get(id);
        return c && !c.sent && c.kind !== "note" && !toConfirm(c);
      })
      .map((o) => o.id),
  );
}

export function summary(results: SendResult[]): string {
  const failed = results.filter((r) => r.error).length;
  const sent = results.length - failed;
  const count = (n: number) => `${n} ${n === 1 ? "comment" : "comments"}`;
  if (failed === 0) return `${count(sent)} sent`;
  return sent > 0 ? `${count(sent)} sent, ${failed} not` : "Nothing was sent";
}
