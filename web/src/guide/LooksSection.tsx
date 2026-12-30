import { useCallback, useEffect, useMemo, useState } from "react";
import type { Api } from "../api";
import type { Hint, Look } from "../types";
import { madeWith } from "./answer";
import { AnswerView } from "./AnswerView";
import { HintList } from "./HintList";
import { LookIcon } from "./LookIcon";
import { labelled, lookState } from "./looks";
import type { CodeLinks, Near } from "./names";
import { useAnswer } from "./useAnswer";

interface Props {
  api: Api;
  ready: boolean;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onSettings: () => void;
  /** All notes of the looks, dismissed ones included. */
  onHints: (h: Hint[]) => void;
  /** Notes the reviewer has not dealt with yet. */
  hints: Hint[];
}

const change: Near = {};

/** Subjects the guide looks at more closely, each only when asked: it costs tokens. */
export function LooksSection({ api, ready, links, onOpen, onSettings, onHints, hints }: Props) {
  const [looks, setLooks] = useState<Look[]>([]);
  const [open, setOpen] = useState(true);
  const [draft, setDraft] = useState<Partial<Look> | null>(null);
  const [error, setError] = useState("");
  const [found, setFound] = useState<Record<string, Hint[]>>({});

  useEffect(() => {
    api.looks().then(setLooks, (e) => setError(String((e as Error).message ?? e)));
  }, [api]);
  useEffect(() => onHints(looks.flatMap((l) => found[l.id] ?? [])), [looks, found, onHints]);
  const report = useCallback((id: string, h: Hint[]) => setFound((f) => ({ ...f, [id]: h })), []);

  const apply = async (next: Promise<Look[]>) => {
    try {
      setLooks(await next);
      setError("");
      setDraft(null);
    } catch (e) {
      setError(String((e as Error).message ?? e));
    }
  };
  if (draft) {
    const save = () => void apply(api.saveLook({ id: draft.id ?? "", name: draft.name ?? "", text: draft.text ?? "" }));
    const keys = (e: React.KeyboardEvent) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) save();
      else if (e.key === "Escape") setDraft(null);
    };
    return (
      <section>
        <div className="guide-title">What should the guide look at?</div>
        <input className="look-name" autoFocus value={draft.name ?? ""} maxLength={60} placeholder="Name, such as Idempotent consumers" onChange={(e) => setDraft({ ...draft, name: e.target.value })} onKeyDown={keys} />
        <textarea className="task-text" rows={6} value={draft.text ?? ""} placeholder="In your own words, in any language: what matters here, and what would be a problem" onChange={(e) => setDraft({ ...draft, text: e.target.value })} onKeyDown={keys} />
        <div className="guide-note">It is there in every review, and runs only when you click it.</div>
        {error && <div className="comment-err">{error}</div>}
        <div className="comment-actions">
          <button onClick={save} disabled={!draft.name?.trim() || !draft.text?.trim()}>
            Save
          </button>
          <button onClick={() => setDraft(null)}>Cancel</button>
          {draft.id && (
            <button className="danger" onClick={() => void apply(api.deleteLook(draft.id!))}>
              Delete
            </button>
          )}
        </div>
      </section>
    );
  }
  return (
    <section className="looks">
      <div className="guide-title">
        <button className="guide-toggle" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? "▾" : "▸"} Look closer
        </button>
        <button className="guide-small" onClick={() => setDraft({})} title="Add a subject of your own">
          + Add your own
        </button>
      </div>
      {error && <div className="comment-err">{error}</div>}
      <div hidden={!open}>
        {looks.map((l) => (
          <LookRow key={`${l.id}\n${l.text}`} api={api} look={l} ready={ready} links={links} onOpen={onOpen} onSettings={onSettings} onFound={report} hints={hints} onEdit={() => setDraft(l)} />
        ))}
      </div>
    </section>
  );
}

interface RowProps extends Pick<Props, "api" | "ready" | "links" | "onOpen" | "onSettings" | "hints"> {
  look: Look;
  onFound: (id: string, h: Hint[]) => void;
  onEdit: () => void;
}

function LookRow({ api, look, ready, links, onOpen, onSettings, hints, onFound, onEdit }: RowProps) {
  const { answer, ask, stop, retry } = useAnswer(api);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (ready) void ask({ kind: "look", look: look.id, cachedOnly: true });
  }, [ready, look.id, ask]);

  const all = useMemo(() => labelled(answer.hints, look.name), [answer.hints, look.name]);
  useEffect(() => onFound(look.id, all), [all, look.id, onFound]);
  const left = hints.filter((h) => all.some((a) => a.id === h.id));
  const state = lookState(answer, left.length);
  const run = (again: boolean) => {
    setOpen(true);
    void ask({ kind: "look", look: look.id, again });
  };
  const note = madeWith(answer.outdated);
  return (
    <div className="look">
      <div className="look-row">
        <LookIcon id={look.id} />
        {answer.state === "idle" ? (
          <span className="look-title" title={look.text}>
            {look.name}
          </span>
        ) : (
          <button className="look-title guide-toggle" onClick={() => setOpen(!open)} aria-expanded={open} title={look.text}>
            {look.name} <span className="look-caret">{open ? "▾" : "▸"}</span>
          </button>
        )}
        <span className="look-state">{state}</span>
        {look.own && (
          <button className="guide-small" onClick={onEdit}>
            Edit
          </button>
        )}
        {answer.state === "running" ? (
          <button className="guide-small" onClick={stop}>
            Hide
          </button>
        ) : answer.state === "done" && !answer.outdated.includes("commits") ? (
          <button className="guide-small" onClick={() => run(true)} title="Look again from the beginning">
            ↻
          </button>
        ) : (
          <button className="look-run" onClick={() => (answer.earlier ? retry() : run(false))} disabled={!ready} title={answer.state === "done" ? "Looks only at what the new commits change" : look.text}>
            {answer.state === "done" ? "Check new commits" : "Look"}
          </button>
        )}
      </div>
      {open && answer.state !== "idle" && (
        <div className="look-answer">
          {note && <div className="guide-note">{note}</div>}
          <AnswerView a={answer} near={change} links={links} onOpen={onOpen} onSettings={onSettings} onRetry={() => (answer.earlier ? retry() : run(false))} />
          <HintList hints={left} onOpen={onOpen} />
        </div>
      )}
    </div>
  );
}
