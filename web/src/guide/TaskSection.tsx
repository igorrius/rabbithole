import { useEffect, useState } from "react";
import type { Api } from "../api";
import { madeWith } from "./answer";
import { AnswerView } from "./AnswerView";
import type { CodeLinks, Near } from "./names";
import { useAnswer } from "./useAnswer";

interface Props {
  api: Api;
  ready: boolean;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onSettings: () => void;
}

const change: Near = {};

/** What the change was supposed to do, and whether it does. The model compares only when asked. */
export function TaskSection({ api, ready, links, onOpen, onSettings }: Props) {
  const [text, setText] = useState<string | null>(null);
  const [draft, setDraft] = useState<string | null>(null);
  const [open, setOpen] = useState(true);
  const [error, setError] = useState("");
  const { answer, ask, stop, retry } = useAnswer(api);

  useEffect(() => {
    api.task().then(
      (t) => setText(t.text),
      () => setText(""),
    );
  }, [api]);
  useEffect(() => {
    if (ready && text) void ask({ kind: "task", cachedOnly: true });
  }, [ready, text, ask]);

  if (text === null) return null;
  const save = async () => {
    const next = (draft ?? "").trim();
    try {
      await api.setTask(next);
    } catch (e) {
      return setError(String((e as Error).message ?? e));
    }
    stop();
    setError("");
    setText(next);
    setDraft(null);
  };
  if (draft !== null)
    return (
      <section>
        <div className="guide-title">What is this change for?</div>
        <textarea
          className="task-text"
          rows={8}
          autoFocus
          value={draft}
          placeholder="Paste the task here, for example from Jira"
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) void save();
            else if (e.key === "Escape") setDraft(null);
          }}
        />
        {error && <div className="comment-err">{error}</div>}
        <div className="comment-actions">
          <button onClick={() => void save()}>Save</button>
          <button onClick={() => setDraft(null)}>Cancel</button>
        </div>
      </section>
    );
  if (!text)
    return (
      <section>
        <button className="guide-toggle" onClick={() => setDraft("")} title="The guide will know what the change is for and can compare it with the task">
          + Add the task
        </button>
      </section>
    );
  const compare = (again: boolean) => void ask({ kind: "task", again });
  const note = madeWith(answer.outdated);
  return (
    <section>
      <div className="guide-title">
        <button className="guide-toggle" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? "▾" : "▸"} The task
        </button>
        <span>
          <button className="guide-small" onClick={() => setDraft(text)}>
            Edit
          </button>{" "}
          {answer.state === "done" && (
            <button className="guide-small" onClick={() => compare(true)} title="Compare again">
              ↻
            </button>
          )}
        </span>
      </div>
      {open && (
        <>
          <div className="task-quote" title={text}>
            {text}
          </div>
          {note && <div className="guide-note">{note}</div>}
          {answer.state === "idle" ? (
            <button onClick={() => compare(false)} disabled={!ready}>
              Compare with the change
            </button>
          ) : (
            <AnswerView a={answer} near={change} links={links} onOpen={onOpen} onSettings={onSettings} onRetry={() => (answer.earlier ? retry() : compare(false))} />
          )}
        </>
      )}
    </section>
  );
}
