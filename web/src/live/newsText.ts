import type { News } from "../types";

export interface Notice {
  text: string;
  /** More about it, for a tooltip. */
  detail: string;
  /** The commit to switch to, once it is ready. */
  head: string | null;
  /** The server already serves another version than this page. */
  reload: boolean;
}

/** What to tell about new commits or changed files, or null; head is the commit this page shows. */
export function noticeOf(news: News | null, head: string): Notice | null {
  if (!news) return null;
  if (news.head !== head) return { text: "Another window has switched to a newer version", detail: "", head: null, reload: true };
  const n = news.next;
  if (!n) return null;
  const more = n.total - n.commits.length;
  return {
    text: n.files ? "Your files have changed" : n.total > 0 ? `${n.total} new ${n.total === 1 ? "commit" : "commits"}: ${n.commits[0]}` : "The branch has changed",
    detail: [...n.commits, ...(more > 0 ? [`… and ${more} more`] : [])].join("\n"),
    head: n.ready ? n.head : null,
    reload: false,
  };
}
