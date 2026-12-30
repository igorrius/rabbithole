import { useEffect, useRef, useState } from "react";
import type { CodeLinks } from "../guide/names";
import { Linked } from "../guide/Rendered";
import { STATUS, toConfirm } from "./checks";
import { draftOf, forget, remember } from "./drafts";
import { MovedBadge } from "./MovedBadge";
import { COMMENT_KINDS, type Comment, type CommentKind, type Side } from "../types";

/** What the box is for: its text is kept under the key while the card is out of sight. */
export interface DraftPlace {
  key: string;
  path: string;
  line: number;
  side: Side;
}

interface BoxProps {
  at: DraftPlace;
  initialKind?: CommentKind;
  initialBody?: string;
  onSave: (kind: CommentKind, body: string) => Promise<void> | void;
  onCancel: () => void;
}

/** Inline editor for a new or existing comment. Ctrl/Cmd+Enter saves, Esc cancels. */
export function CommentBox({ at, initialKind = "remark", initialBody = "", onSave, onCancel }: BoxProps) {
  const [kept] = useState(() => draftOf(at.key));
  const [kind, setKind] = useState<CommentKind>(kept?.kind ?? initialKind);
  const [body, setBody] = useState(kept?.body ?? initialBody);
  const keep = (kind: CommentKind, body: string) => {
    const { key, ...place } = at;
    remember(key, { ...place, kind, body }, { kind: initialKind, body: initialBody });
  };
  const change = (kind: CommentKind, body: string) => {
    setKind(kind);
    setBody(body);
    keep(kind, body);
  };
  const cancel = () => {
    forget(at.key);
    onCancel();
  };
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const ta = useRef<HTMLTextAreaElement>(null);
  // One that comes back into sight does not take the keys from the code.
  useEffect(() => void (kept || ta.current?.focus()), [kept]);

  const save = async () => {
    if (!body.trim() || busy) return;
    setBusy(true);
    setErr(null);
    forget(at.key); // before the saved comment arrives and its card asks
    try {
      await onSave(kind, body);
    } catch (e) {
      keep(kind, body);
      setErr(String((e as Error).message ?? e));
      setBusy(false);
    }
  };

  return (
    <div
      className="comment-box"
      data-draft={at.key}
      onKeyDown={(e) => {
        e.stopPropagation(); // keep editor shortcuts (C, R, F7) out of the textarea
        if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
          e.preventDefault();
          save();
        } else if (e.key === "Escape") {
          e.preventDefault();
          cancel();
        }
      }}
      onMouseDown={(e) => e.stopPropagation()}
    >
      <div className="comment-kinds">
        {COMMENT_KINDS.map((k) => (
          <button key={k} className={`kind kind-${k}${k === kind ? " on" : ""}`} onClick={() => change(k, body)}>
            {k}
          </button>
        ))}
      </div>
      <textarea ref={ta} rows={3} value={body} onChange={(e) => change(kind, e.target.value)} placeholder="Comment… (Ctrl+Enter to save, Esc to cancel)" />
      {err && <div className="comment-err">{err}</div>}
      <div className="comment-actions">
        <button onClick={save} disabled={busy || !body.trim()}>Save</button>
        <button onClick={cancel}>Cancel</button>
      </div>
    </div>
  );
}

/** What the reviewer wrote, with links to the places it mentions. Text with a block of code stays as it is. */
export function CommentText({ c, text = c.body, links, onOpen }: { c: Comment; text?: string; links: CodeLinks; onOpen: (path: string, line: number) => void }) {
  if (text.includes("```")) return text;
  return <Linked text={text} links={links} onOpen={onOpen} near={{ path: c.path, line: c.side === "new" ? c.line : 0 }} />;
}

interface CardProps {
  c: Comment;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onUpdate: (kind: CommentKind, body: string) => Promise<void>;
  onDelete: () => Promise<void>;
  onSettle: (settled: boolean) => void;
  /** Settles it and resolves its discussion in the merge request, if there is an open one. */
  onResolve?: () => void;
  /** Where its older text is, GitLab or GitHub, and what opens the window that replaces it. */
  service?: string;
  onUpdateThere?: () => void;
}

/** A saved comment shown inline under its line. */
export function CommentCard({ c, links, onOpen, onUpdate, onDelete, onSettle, onResolve, service, onUpdateThere }: CardProps) {
  const at = { key: `edit:${c.id}`, path: c.path, line: c.line, side: c.side };
  const [editing, setEditing] = useState(() => !!draftOf(at.key));
  if (editing)
    return (
      <CommentBox
        at={at}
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
      <MovedBadge from={c.movedFrom} was={c.renamedFrom} />
      <span className="comment-body">
        <CommentText c={c} links={links} onOpen={onOpen} />
      </span>
      {c.sent && (
        <a className="sent" href={c.sent.link} target="_blank" rel="noreferrer" title={c.sent.changed ? "It was sent to the merge request before you edited it here" : "Open it in the merge request"}>
          {c.sent.changed ? "sent, edited since" : "sent"}
        </a>
      )}
      <span className="comment-tools">
        {toConfirm(c) && (
          <>
            <button onClick={() => onSettle(true)} title="Nothing is left to do: fold it and leave it out of the report">
              Settle
            </button>
            <button onClick={() => onSettle(false)} title="The guide is wrong: the comment stays open">
              Still open
            </button>
          </>
        )}
        {onUpdateThere && c.sent?.changed && !c.settled && (
          <button onClick={onUpdateThere} title="Shows both texts first; nothing changes there before you confirm it">
            Update in {service}…
          </button>
        )}
        {onResolve && (
          <button onClick={onResolve} title="Settle it here and resolve its discussion in the merge request">
            Resolve
          </button>
        )}
        <button onClick={() => setEditing(true)}>Edit</button>
        <button onClick={() => onDelete()}>Delete</button>
      </span>
    </div>
  );
}
