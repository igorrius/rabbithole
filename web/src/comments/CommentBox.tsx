import { useEffect, useRef, useState } from "react";
import { STATUS } from "./checks";
import { COMMENT_KINDS, type Comment, type CommentKind } from "../types";

interface BoxProps {
  initialKind?: CommentKind;
  initialBody?: string;
  onSave: (kind: CommentKind, body: string) => Promise<void> | void;
  onCancel: () => void;
}

/** Inline editor for a new or existing comment. Ctrl/Cmd+Enter saves, Esc cancels. */
export function CommentBox({ initialKind = "remark", initialBody = "", onSave, onCancel }: BoxProps) {
  const [kind, setKind] = useState<CommentKind>(initialKind);
  const [body, setBody] = useState(initialBody);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const ta = useRef<HTMLTextAreaElement>(null);
  useEffect(() => ta.current?.focus(), []);

  const save = async () => {
    if (!body.trim() || busy) return;
    setBusy(true);
    setErr(null);
    try {
      await onSave(kind, body);
    } catch (e) {
      setErr(String((e as Error).message ?? e));
      setBusy(false);
    }
  };

  return (
    <div
      className="comment-box"
      onKeyDown={(e) => {
        e.stopPropagation(); // keep editor shortcuts (C, R, F7) out of the textarea
        if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
          e.preventDefault();
          save();
        } else if (e.key === "Escape") {
          e.preventDefault();
          onCancel();
        }
      }}
      onMouseDown={(e) => e.stopPropagation()}
    >
      <div className="comment-kinds">
        {COMMENT_KINDS.map((k) => (
          <button key={k} className={`kind kind-${k}${k === kind ? " on" : ""}`} onClick={() => setKind(k)}>
            {k}
          </button>
        ))}
      </div>
      <textarea ref={ta} rows={3} value={body} onChange={(e) => setBody(e.target.value)} placeholder="Comment… (Ctrl+Enter to save, Esc to cancel)" />
      {err && <div className="comment-err">{err}</div>}
      <div className="comment-actions">
        <button onClick={save} disabled={busy || !body.trim()}>Save</button>
        <button onClick={onCancel}>Cancel</button>
      </div>
    </div>
  );
}

interface CardProps {
  c: Comment;
  onUpdate: (kind: CommentKind, body: string) => Promise<void>;
  onDelete: () => Promise<void>;
}

/** A saved comment shown inline under its line. */
export function CommentCard({ c, onUpdate, onDelete }: CardProps) {
  const [editing, setEditing] = useState(false);
  if (editing)
    return (
      <CommentBox
        initialKind={c.kind}
        initialBody={c.body}
        onSave={async (k, b) => {
          await onUpdate(k, b);
          setEditing(false);
        }}
        onCancel={() => setEditing(false)}
      />
    );
  return (
    <div className={`comment-card kind-${c.kind}${c.outdated ? " outdated" : ""}`} onMouseDown={(e) => e.stopPropagation()}>
      <span className={`kind-badge kind-${c.kind}`}>{c.kind}</span>
      {c.check ? (
        <span className={`status status-${c.check.status}`} title={c.check.reason}>
          {STATUS[c.check.status]}
        </span>
      ) : (
        c.outdated && <span className="outdated-badge">the line has changed</span>
      )}
      <span className="comment-body">{c.body}</span>
      <span className="comment-tools">
        <button onClick={() => setEditing(true)}>Edit</button>
        <button onClick={() => onDelete()}>Delete</button>
      </span>
    </div>
  );
}
