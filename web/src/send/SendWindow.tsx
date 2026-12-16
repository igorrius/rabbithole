import { useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { PathText } from "../nav/PathText";
import type { Comment, Outgoing, SendResult } from "../types";
import { chosenAtFirst, summary } from "./send";

interface Props {
  api: Api;
  comments: Comment[];
  /** What people call the merge request. */
  request: string;
  /** In the language of the report. */
  translated: boolean;
  onSent: () => void;
  onClose: () => void;
}

/** What would be written to the merge request, word by word. Only the button at the end sends it. */
export function SendWindow({ api, comments, request, translated, onSent, onClose }: Props) {
  const [preview, setPreview] = useState<Outgoing[] | null>(null);
  const [chosen, setChosen] = useState<ReadonlySet<number>>(new Set());
  const [results, setResults] = useState<SendResult[]>([]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const atFirst = useRef(comments);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.focus();
    api.outgoing(translated).then(
      (p) => {
        setPreview(p);
        setChosen(chosenAtFirst(p, atFirst.current));
      },
      (e) => setProblem(String((e as Error).message ?? e)),
    );
  }, [api, translated]);

  const byId = new Map(comments.map((c) => [c.id, c]));
  const result = (id: number) => results.find((r) => r.id === id);
  const link = (id: number) => result(id)?.link ?? byId.get(id)?.sent?.link;
  const going = (preview ?? []).filter((o) => chosen.has(o.id) && !link(o.id));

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
      <div ref={box} tabIndex={-1} className="qo send" role="dialog" aria-label={`Send comments to ${request}`} onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => (e.stopPropagation(), e.key === "Escape" && !busy && onClose())}>
        <div className="send-head">
          <b>Send comments to {request}</b>
          <div className="ctx-dim">This is what everybody there will read. It is written in your name and cannot be taken back from here.</div>
        </div>
        <div className="send-list">
          {!preview && !problem && <div className="empty">Loading…</div>}
          {preview?.map((o) => {
            const c = byId.get(o.id);
            const at = link(o.id);
            const error = result(o.id)?.error;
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
                      ✓ Sent
                    </a>
                  ) : (
                    o.general && <span title="The website cannot show a comment on this line, so it goes there with a link to the place">as a general comment</span>
                  )}
                </span>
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
              Send {going.length} {going.length === 1 ? "comment" : "comments"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
