import { useState } from "react";
import { MovedBadge } from "../comments/MovedBadge";
import { STATUS } from "../comments/checks";
import type { CodeLinks } from "../guide/names";
import { Linked, Rendered } from "../guide/Rendered";
import type { Discussion, DiscussionNote } from "../types";
import { Source } from "./Source";
import { beginning, plain, replies } from "./discussions";

interface Props {
  d: Discussion;
  /** GitLab or GitHub. */
  service: string;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onResolve: (d: Discussion, resolved: boolean) => Promise<void>;
  onReply: (d: Discussion, body: string) => Promise<void>;
  /** Unfolded from the start. */
  initial?: boolean;
  onToggle?: (open: boolean) => void;
}

function When({ note }: { note: DiscussionNote }) {
  const at = new Date(note.createdAt);
  return (
    <a href={note.link} target="_blank" rel="noreferrer" title={`${at.toLocaleString()}\nOpen it on the website`}>
      {at.toLocaleDateString(undefined, { day: "numeric", month: "short" })}
    </a>
  );
}

/** Replies that are being written: a card is made anew when it scrolls away or a message arrives. */
const drafts = new Map<string, string>();

/** Answers and decisions; all of them happen in the merge request. */
function Actions({ d, onResolve, onReply }: Pick<Props, "d" | "onResolve" | "onReply">) {
  const [text, set] = useState<string | null>(() => drafts.get(d.id) ?? null);
  const setText = (t: string | null) => {
    if (t) drafts.set(d.id, t);
    else drafts.delete(d.id);
    set(t);
  };
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const run = async (what: () => Promise<void>) => {
    setBusy(true);
    setProblem("");
    try {
      await what();
      setText(null);
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
    setBusy(false);
  };
  const send = () => text?.trim() && !busy && void run(() => onReply(d, text));
  return (
    <div
      className="talk-actions"
      onKeyDown={(e) => {
        e.stopPropagation(); // the keys of the editor
        if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) send();
        else if (e.key === "Escape" && !busy) setText(null);
      }}
    >
      {text !== null && <textarea autoFocus rows={3} value={text} disabled={busy} onChange={(e) => setText(e.target.value)} placeholder="Reply in the merge request… (Ctrl+Enter to send, Esc to cancel)" />}
      {problem && <div className="send-error">{problem}</div>}
      <div className="talk-buttons">
        {text === null ? (
          <button onClick={() => setText("")}>Reply</button>
        ) : (
          <>
            <button onClick={send} disabled={busy || !text.trim()}>
              Send reply
            </button>
            <button onClick={() => setText(null)} disabled={busy}>
              Cancel
            </button>
          </>
        )}
        {d.resolvable && text === null && (
          <button onClick={() => void run(() => onResolve(d, !d.resolved))} disabled={busy} title="In the merge request, for everybody">
            {d.resolved ? "Reopen" : "Resolve"}
          </button>
        )}
      </div>
    </div>
  );
}

/** What other people have written: one line until it is unfolded. */
export function DiscussionCard({ d, service, links, onOpen, onResolve, onReply, initial = false, onToggle }: Props) {
  const [open, setOpen] = useState(initial);
  const more = replies(d);
  return (
    <div className="talk-card" onMouseDown={(e) => e.stopPropagation()}>
      <button
        className="talk-line"
        aria-expanded={open}
        title={open ? "Fold" : "Read the discussion"}
        onClick={() => {
          setOpen(!open);
          onToggle?.(!open);
        }}
      >
        <span className="talk-caret">{open ? "▾" : "▸"}</span>
        <Source service={service} />
        <span className="talk-author">{d.notes[0].author}</span>
        <span className="talk-text">{open ? "" : beginning(d.notes[0].body)}</span>
        {d.check && !d.resolved && <span className={`status status-${d.check.status}`}>{STATUS[d.check.status]}</span>}
        <MovedBadge from={d.movedFrom} was={d.renamedFrom} />
        {d.outdated && <span className="outdated-badge">the line has changed</span>}
        {more && <span className="talk-more">{more}</span>}
      </button>
      {open &&
        d.notes.map((n, i) => (
          <div key={i} className="talk-note">
            <div className="talk-by">
              <b>{n.author}</b> <When note={n} />
            </div>
            <div className="guide-answer">
              <Rendered text={plain(n.body)} links={links} onOpen={onOpen} near={{ path: d.path, line: d.side === "new" ? d.line : 0 }} />
            </div>
          </div>
        ))}
      {open && d.check?.reason && !d.resolved && (
        <div className="talk-note talk-check">
          <span className={`status status-${d.check.status}`}>{STATUS[d.check.status]}</span> <Linked text={d.check.reason} links={links} onOpen={onOpen} near={{ path: d.path, line: d.line }} />
        </div>
      )}
      {open && <Actions d={d} onResolve={onResolve} onReply={onReply} />}
    </div>
  );
}
