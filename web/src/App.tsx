import { useCallback, useEffect, useMemo, useState } from "react";
import { createApi, takeToken } from "./api";
import type { Comment, FileDiff, Review } from "./types";
import { FileTree } from "./files/FileTree";
import { DiffView } from "./diff/DiffView";
import { Layout } from "./layout/Layout";
import { useEditorComments, type CommentHandlers } from "./comments/editorComments";
import { CommentsPanel } from "./comments/CommentsPanel";
import { ReportTab } from "./report/ReportTab";
import { QuickOpen } from "./quickopen/QuickOpen";
import { useGlobalKeys } from "./keymap";

const api = createApi(takeToken());

type Reveal = { side: "old" | "new"; line: number } | null;

export function App() {
  const [review, setReview] = useState<Review | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tabs, setTabs] = useState<string[]>([]);
  const [active, setActive] = useState<string | null>(null);
  const [diffs, setDiffs] = useState<Record<string, FileDiff>>({});
  const [reviewed, setReviewed] = useState<Record<string, boolean>>({});
  const [comments, setComments] = useState<Comment[]>([]);
  const [bottom, setBottom] = useState<"comments" | "report">("comments");
  const [reveal, setReveal] = useState<Reveal>(null);
  const [quickOpen, setQuickOpen] = useState(false);

  const reloadComments = useCallback(() => api.comments().then(setComments), []);

  useEffect(() => {
    api.review().then(setReview).catch((e) => setError(String(e.message ?? e)));
    api.reviewed().then(setReviewed).catch(() => {});
    reloadComments().catch(() => {});
  }, [reloadComments]);

  const open = useCallback((path: string, opts: { full?: boolean; reveal?: Reveal } = {}) => {
    setTabs((t) => (t.includes(path) ? t : [...t, path]));
    setActive(path);
    setReveal(opts.reveal ?? null);
    setDiffs((d) => {
      if (d[path] && !opts.full) return d;
      api.diff(path, opts.full).then((fd) => setDiffs((x) => ({ ...x, [path]: fd }))).catch((e) => setError(String(e.message ?? e)));
      return d;
    });
  }, []);

  const close = (path: string) => {
    const n = tabs.filter((x) => x !== path);
    setTabs(n);
    if (active === path) setActive(n[n.length - 1] ?? null);
  };

  const handlers: CommentHandlers = useMemo(
    () => ({
      add: async (a, kind, body) => {
        if (!active) return;
        await api.addComment({ path: active, side: a.side, line: a.line, hunkId: a.hunkId, kind, body });
        await reloadComments();
      },
      update: async (id, kind, body) => {
        await api.updateComment(id, kind, body);
        await reloadComments();
      },
      remove: async (id) => {
        await api.deleteComment(id);
        await reloadComments();
      },
      toggleReviewed: (hunkId) => {
        setReviewed((r) => {
          const on = !r[hunkId];
          api.setReviewed(hunkId, on).catch((e) => setError(String(e.message ?? e)));
          const n = { ...r };
          if (on) n[hunkId] = true;
          else delete n[hunkId];
          return n;
        });
      },
    }),
    [active, reloadComments],
  );

  const fileComments = useMemo(() => comments.filter((c) => c.path === active), [comments, active]);
  const editor = useEditorComments(fileComments, handlers);

  const keys = useMemo(() => ({ quickOpen: () => setQuickOpen(true) }), []);
  useGlobalKeys(keys);

  const fd = active ? diffs[active] : undefined;
  const title = review ? `${review.headRef} → ${review.baseRef}` : "rabbithole";
  useEffect(() => {
    document.title = `rabbithole · ${title}`;
  }, [title]);

  if (error && !review) return <div className="fatal">rabbithole: {error}</div>;
  if (!review) return <div className="loading">Loading review…</div>;

  const reportName = `review-${review.headRef.replace(/[^A-Za-z0-9._-]+/g, "-")}.md`;
  const totalHunks = review.files.reduce((n, f) => n + f.hunks.length, 0);
  const doneHunks = review.files.reduce((n, f) => n + f.hunks.filter((h) => reviewed[h]).length, 0);

  return (
    <>
      <Layout
        header={
          <>
            <span className="brand">rabbithole</span>
            <span className="range">{title}</span>
            <span className="shas">
              {review.mergeBase.slice(0, 7)}..{review.head.slice(0, 7)}
            </span>
            <span className="progress" title="Reviewed hunks">
              ✓ {doneHunks}/{totalHunks}
            </span>
            {review.warnings.map((w) => (
              <span key={w} className="warning" title={w}>
                ⚠ {w}
              </span>
            ))}
            {error && (
              <span className="warning" onClick={() => setError(null)} title="Dismiss">
                ⚠ {error}
              </span>
            )}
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
            {!active && (
              <div className="empty">
                Pick a file on the left or press Ctrl/Cmd+P. In the editor: F7 / Shift+F7 next/previous change, C comment, R mark hunk reviewed.
              </div>
            )}
            {active && !fd && <div className="empty">Loading diff…</div>}
            {fd && fd.large && (
              <div className="empty">
                Large diff collapsed. <button onClick={() => open(fd.path, { full: true })}>Load anyway</button>
              </div>
            )}
            {fd && !fd.large && fd.hunks.length === 0 && <div className="empty">No textual changes ({fd.status}).</div>}
            {fd && !fd.large && fd.hunks.length > 0 && (
              <DiffView key={fd.path} fd={fd} reviewed={reviewed} extensions={editor.extensions} onView={editor.onView} reveal={reveal} />
            )}
          </>
        }
        right={<div className="guide-placeholder">Guide — coming in M2</div>}
        bottom={
          <>
            <div className="tabs bottom-tabs">
              <div className={`tab${bottom === "comments" ? " active" : ""}`} onClick={() => setBottom("comments")}>
                Comments ({comments.length})
              </div>
              <div className={`tab${bottom === "report" ? " active" : ""}`} onClick={() => setBottom("report")}>
                Report
              </div>
            </div>
            <div className="bottom-body">
              {bottom === "comments" ? (
                <CommentsPanel comments={comments} onJump={(c) => open(c.path, { reveal: { side: c.side, line: c.line } })} />
              ) : (
                <ReportTab api={api} comments={comments} fileName={reportName} />
              )}
            </div>
          </>
        }
      />
      {quickOpen && (
        <QuickOpen
          paths={review.files.map((f) => f.path)}
          onPick={(p) => {
            setQuickOpen(false);
            open(p);
          }}
          onClose={() => setQuickOpen(false)}
        />
      )}
    </>
  );
}
