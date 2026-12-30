import { useEffect, useState } from "react";
import type { Api } from "../api";
import type { News } from "../types";
import { noticeOf } from "./newsText";

const EVERY = 4000;

interface Props {
  api: Api;
  /** The commit this page shows. */
  head: string;
  /** Saves what is not saved yet; false means that something would be lost. */
  onLeave: () => Promise<boolean>;
}

/** Tells about new commits and changed files. The code on the screen changes only on request. */
export function NewsBar({ api, head, onLeave }: Props) {
  const [news, setNews] = useState<News | null>(null);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    let gone = false;
    const look = async () => {
      if (!document.hidden) await api.news().then((n) => !gone && setNews(n), () => {}); // rabbithole may have been stopped
      if (!gone) timer = setTimeout(look, EVERY);
    };
    const seen = () => {
      if (document.hidden) return;
      clearTimeout(timer);
      void look();
    };
    void look();
    document.addEventListener("visibilitychange", seen);
    return () => {
      gone = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", seen);
    };
  }, [api]);

  const n = noticeOf(news, head);
  if (!n) return null;
  const go = async () => {
    setBusy(true);
    setProblem("");
    if (!(await onLeave())) setProblem("Save or close the open comment first");
    else if (n.reload) return window.location.reload();
    else if (n.head)
      try {
        await api.switchTo(n.head);
        return window.location.reload();
      } catch {
        setProblem("Something newer has arrived, it is being prepared");
      }
    setBusy(false);
  };
  return (
    <span className="news" role="status" title={n.detail}>
      <span className="news-text">{problem || n.text}</span>
      <button onClick={() => void go()} disabled={busy || (!n.reload && !n.head)} title={n.head || n.reload ? "Your place, comments and threads stay" : "The code is being indexed; you can go on meanwhile"}>
        {n.head || n.reload ? "Show" : "Preparing…"}
      </button>
    </span>
  );
}
