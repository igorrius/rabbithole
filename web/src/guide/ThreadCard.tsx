import { baseName } from "../nav/symbols";
import { quote } from "../pick/fragment";
import { byText, idle, type Answer } from "./answer";
import { AnswerView, Cost } from "./AnswerView";
import { Composer } from "./Composer";
import type { CodeLinks, Near } from "./names";
import { Rendered } from "./Rendered";
import { forgotten, pending, threadGist, type Thread } from "./threads";

interface Props {
  thread: Thread;
  /** The answer on its way, or the problem that came instead. */
  live: Answer | undefined;
  /** The thread is about an earlier commit. */
  old: boolean;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onSettings: () => void;
  onToggle: () => void;
  onRead: (read: boolean) => void;
  onReply: (text: string) => void;
  /** Asks for the last answer again. */
  onRetry: () => void;
  onStop: () => void;
  onDelete: () => void;
}

/** One conversation with the guide. */
export function ThreadCard({ thread: t, live, old, links, onOpen, onSettings, onToggle, onRead, onReply, onRetry, onStop, onDelete }: Props) {
  const near: Near = { symbol: t.symbol, path: t.path, line: t.line };
  const busy = live?.state === "running";
  const { path, line = 0 } = t;
  const gist = t.closed ? threadGist(t) : null;
  const place = path && (
    <button className="guide-link" onClick={() => onOpen(path, line)} title={`Open ${path}${line > 0 ? `:${line}` : ""}`}>
      {baseName(path)}
      {line > 0 && `:${line}`}
    </button>
  );
  const left = forgotten(t);
  const code = t.fragment && quote(t.fragment.text);
  // The title already says what a one-line first question does.
  const said = t.messages[0]?.role === "user" && t.messages[0].text.trim() === t.title.trim() ? t.messages.slice(1) : t.messages;
  // A new explanation takes the place of the old one, which stays until then.
  const messages = busy && !pending(t) ? [] : said;
  return (
    <section className={`thread${t.closed ? " closed" : ""}`} data-thread={t.id}>
      <div className="thread-head">
        <button className={`thread-title${t.kind === "explain" ? " thread-code" : ""}`} onClick={onToggle} aria-expanded={!t.closed} title={t.title}>
          <span className="thread-arrow">{t.closed ? "▸" : "▾"}</span> {t.title}
        </button>
        {busy && t.closed && <span className="guide-wait" title={byText(live.by)}>…</span>}
        <button className="guide-small" onClick={() => onRead(!t.read)} title={t.read ? "Return from the archive" : "Mark as read and move to the archive"}>
          {t.read ? "Return" : "✓ Read"}
        </button>
        {t.read && (
          <button className="guide-small" onClick={onDelete} title="Delete this thread for good">
            Delete
          </button>
        )}
      </div>
      {gist && (gist.code || gist.answer || place) && (
        <div className="thread-gist">
          {(gist.code || place) && (
            <div className="thread-about">
              {gist.code && (
                <code title={t.fragment?.text ?? t.symbol} onClick={onToggle}>
                  {gist.code}
                </code>
              )}
              {place}
            </div>
          )}
          {gist.answer && (
            <div className="thread-answer" onClick={onToggle}>
              {gist.answer}
            </div>
          )}
        </div>
      )}
      {!t.closed && (
        <div className="thread-body">
          <div className="thread-place">
            {place}
            {old && <span title="The code has changed since then">earlier version</span>}
            {t.kind === "explain" && t.messages.length === 1 && !live && (
              <button className="guide-small" onClick={onRetry} title="Explain again">
                ↻
              </button>
            )}
          </div>
          {code && (
            <pre className="thread-fragment">
              {code.text}
              {code.more > 0 && <span className="ctx-dim">{`\n… ${code.more} more lines`}</span>}
            </pre>
          )}
          {messages.map((m, i) =>
            m.role === "user" ? (
              <div key={i} className="guide-question">
                {m.text}
              </div>
            ) : (
              <div key={i} className="guide-answer">
                <Rendered text={m.text} onOpen={onOpen} links={links} near={near} />
                <Cost of={m.cost ?? 0} />
              </div>
            ),
          )}
          {live && <AnswerView a={live} near={near} links={links} onOpen={onOpen} onSettings={onSettings} onRetry={onRetry} />}
          {!live && pending(t) && <AnswerView a={{ ...idle, state: "error", problem: "stopped" }} near={near} links={links} onOpen={onOpen} onSettings={onSettings} onRetry={onRetry} />}
          {left && <div className="guide-note thread-left">{left}</div>}
          {busy ? (
            <button className="thread-stop" onClick={onStop}>
              Stop
            </button>
          ) : (
            !pending(t) && <Composer keep={t.id} rows={1} placeholder="Reply…" onSend={onReply} />
          )}
        </div>
      )}
    </section>
  );
}
