import { toConfirm } from "../comments/checks";
import type { Comment, Outgoing, SendResult } from "../types";

/** What is chosen at first: not what is there already, and not what may not be meant for the author. */
export function chosenAtFirst(preview: Outgoing[], comments: Comment[]): Set<number> {
  const byId = new Map(comments.map((c) => [c.id, c]));
  return new Set(
    preview
      .filter(({ id, there }) => {
        const c = byId.get(id);
        if (!c || toConfirm(c)) return false;
        return c.sent ? !!there : c.kind !== "note";
      })
      .map((o) => o.id),
  );
}

const count = (n: number) => `${n} ${n === 1 ? "comment" : "comments"}`;

/** What the button does with the chosen ones. */
export function action(going: Outgoing[]): string {
  const updates = going.filter((o) => o.there).length;
  const fresh = going.length - updates;
  if (updates === 0) return `Send ${count(fresh)}`;
  return fresh > 0 ? `Send ${count(fresh)}, update ${updates}` : `Update ${count(updates)}`;
}

export function summary(results: SendResult[]): string {
  const failed = results.filter((r) => r.error).length;
  const updated = results.filter((r) => !r.error && r.updated).length;
  const sent = results.length - failed - updated;
  if (sent + updated === 0) return "Nothing was sent";
  const parts = [sent > 0 && `${count(sent)} sent`, updated > 0 && `${sent > 0 ? updated : count(updated)} updated`, failed > 0 && `${failed} not`];
  return parts.filter(Boolean).join(", ");
}
