import { useCallback, useEffect, useMemo, useState } from "react";
import { createApi, takeToken } from "./api";
import type { FileDiff, Review } from "./types";
import { FileTree } from "./files/FileTree";
import { DiffView } from "./diff/DiffView";
import { Layout } from "./layout/Layout";

const api = createApi(takeToken());

export function App() {
  const [review, setReview] = useState<Review | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tabs, setTabs] = useState<string[]>([]);
  const [active, setActive] = useState<string | null>(null);
  const [diffs, setDiffs] = useState<Record<string, FileDiff>>({});
  const [reviewed, setReviewed] = useState<Record<string, boolean>>({});

  useEffect(() => {
    api.review().then(setReview).catch((e) => setError(String(e.message ?? e)));
    api.reviewed().then(setReviewed).catch(() => {});
  }, []);

  const open = useCallback((path: string, full = false) => {
    setTabs((t) => (t.includes(path) ? t : [...t, path]));
    setActive(path);
    setDiffs((d) => {
      if (d[path] && !full) return d;
      api.diff(path, full).then((fd) => setDiffs((x) => ({ ...x, [path]: fd }))).catch((e) => setError(String(e.message ?? e)));
      return d;
    });
  }, []);

  const close = (path: string) => {
    setTabs((t) => {
      const n = t.filter((x) => x !== path);
      if (active === path) setActive(n[n.length - 1] ?? null);
      return n;
    });
  };

  const fd = active ? diffs[active] : undefined;
  const title = useMemo(() => (review ? `${review.headRef} → ${review.baseRef}` : "rabbithole"), [review]);
  useEffect(() => {
    document.title = `rabbithole · ${title}`;
  }, [title]);

  if (error && !review) return <div className="fatal">rabbithole: {error}</div>;
  if (!review) return <div className="loading">Loading review…</div>;

  return (
    <Layout
      header={
        <>
          <span className="brand">rabbithole</span>
          <span className="range">{title}</span>
          <span className="shas">
            {review.mergeBase.slice(0, 7)}..{review.head.slice(0, 7)}
          </span>
          {review.warnings.map((w) => (
            <span key={w} className="warning" title={w}>
              ⚠ {w}
            </span>
          ))}
        </>
      }
      left={<FileTree files={review.files} active={active} reviewed={reviewed} onOpen={(p) => open(p)} />}
      center={
        <>
          <div className="tabs">
            {tabs.map((t) => (
              <div key={t} className={`tab${t === active ? " active" : ""}`} onClick={() => setActive(t)}>
                {t.split("/").pop()}
                <span
                  className="close"
                  onClick={(e) => {
                    e.stopPropagation();
                    close(t);
                  }}
                >
                  ×
                </span>
              </div>
            ))}
          </div>
          {active && <div className="breadcrumb">{active}</div>}
          {!active && <div className="empty">Pick a file on the left. F7 / Shift+F7 jump between changes.</div>}
          {active && !fd && <div className="empty">Loading diff…</div>}
          {fd && fd.large && (
            <div className="empty">
              Large diff collapsed. <button onClick={() => open(fd.path, true)}>Load anyway</button>
            </div>
          )}
          {fd && !fd.large && fd.hunks.length === 0 && (
            <div className="empty">No textual changes ({fd.status}).</div>
          )}
          {fd && !fd.large && fd.hunks.length > 0 && <DiffView key={fd.path} fd={fd} reviewed={reviewed} />}
        </>
      }
      right={<div className="guide-placeholder">Guide — coming in M2</div>}
      bottom={<div className="empty">Comments · Report</div>}
    />
  );
}
