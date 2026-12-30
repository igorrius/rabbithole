import { useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { PathText } from "../nav/PathText";
import type { Comment, Outgoing, SendResult } from "../types";
import { action, chosenAtFirst, summary } from "./send";

interface Props {
  api: Api;
  comments: Comment[];
  /** What people call the merge request. */
  request: string;
  /** In the language of the report. */
  translated: boolean;
  /** The only comment to show, or all of the report. */
  only?: number;
  onSent: () => void;
  onClose: () => void;
}

/** What would be written to the merge request, word by word. Only the button at the end sends it. */
export function SendWindow({ api, comments, request, translated, only, onSent, onClose }: Props) {
  const [preview, setPreview] = useState<Outgoing[] | null>(null);
  const [chosen, setChosen] = useState<ReadonlySet<number>>(new Set());
  const [results, setResults] = useState<SendResult[]>([]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const atFirst = useRef(comments);
  const sent = useRef(onSent);
  sent.current = onSent;
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.focus();
    api.outgoing(translated).then(
      (all) => {
        const p = all.filter((o) => only === undefined || o.id === only);
        setPreview(p);
        setChosen(chosenAtFirst(p, atFirst.current));
        // The merge request says the same already, and the server has noted that.
        if (all.some((o) => !o.there && !o.problem && atFirst.current.find((c) => c.id === o.id)?.sent?.changed)) sent.current();
      },
      (e) => setProblem(String((e as Error).message ?? e)),
    );
  }, [api, translated, only]);

  const byId = new Map(comments.map((c) => [c.id, c]));
  const result = (id: number) => results.find((r) => r.id === id);
  /** Where it is, if nothing is left to do. */
  const link = (o: Outgoing) => result(o.id)?.link ?? (o.there ? undefined : byId.get(o.id)?.sent?.link);
  const going = (preview ?? []).filter((o) => chosen.has(o.id) && !link(o));

  const title = only === undefined ? `Send comments to ${request}` : `Update a comment in ${request}`;

  const send = async () => {
    setBusy(true);
    setProblem("");
    try {
      const got = await api.send(going);
      setResults((old) => [...old.filter((r) => !got.some((g) => g.id === r.id)), ...got]);
      onSent();
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
    setBusy(false);
  };

  return (
    <div className="qo-backdrop" onMouseDown={() => !busy && onClose()}>
      <div ref={box} tabIndex={-1} className="qo send" role="dialog" aria-label={title} onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => (e.stopPropagation(), e.key === "Escape" && !busy && onClose())}>
        <div className="send-head">
          <b>{title}</b>
          <div className="ctx-dim">This is what everybody there will read. It is written in your name and cannot be taken back from here.</div>
        </div>
        <div className="send-list">
          {!preview && !problem && <div className="empty">Loading…</div>}
          {preview?.map((o) => {
            const c = byId.get(o.id);
            const at = link(o);
            const error = result(o.id)?.error ?? o.problem;
            return (
              <label key={o.id} className={`send-item${chosen.has(o.id) || at ? "" : " off"}`}>
                <input
                  type="checkbox"
                  checked={!!at || chosen.has(o.id)}
                  disabled={!!at || busy}
                  onChange={(e) => {
                    const on = e.target.checked;
                    setChosen((s) => new Set(on ? [...s, o.id] : [...s].filter((id) => id !== o.id)));
                  }}
                />
                <span className="send-place">
                  {c && <PathText path={`${c.path}:${c.line}`} />}
                  {at ? (
                    <a href={at} target="_blank" rel="noreferrer">
                      {result(o.id)?.updated ? "✓ Updated" : o.problem ? "Sent, edited since" : "✓ Sent"}
                    </a>
                  ) : o.there ? (
                    <a href={c?.sent?.link} target="_blank" rel="noreferrer" title="Open it in the merge request">
                      replaces what is there
                    </a>
                  ) : (
                    o.general && <span title="The website cannot show a comment on this line, so it goes there with a link to the place">as a general comment</span>
                  )}
                </span>
                {o.there && !at && (
                  <span className="send-was">
                    <span className="send-label">There now</span>
                    <span className="send-body">{o.there}</span>
                    <span className="send-label">New text</span>
                  </span>
                )}
                <span className="send-body">{o.body}</span>
                {error && <span className="send-error">{error}</span>}
              </label>
            );
          })}
        </div>
        {problem && <div className="send-error send-head">{problem}</div>}
        <div className="send-foot">
          <span role="status">{busy ? "Sending…" : results.length > 0 && summary(results)}</span>
          <button onClick={onClose} disabled={busy}>
            {results.length > 0 ? "Close" : "Cancel"}
          </button>
          {(going.length > 0 || results.length === 0) && (
            <button className="primary" onClick={() => void send()} disabled={busy || going.length === 0}>
              {action(going)}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
