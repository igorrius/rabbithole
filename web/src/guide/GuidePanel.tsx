import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { keysOf } from "../keys";
import { baseName, symbolLabel } from "../nav/symbols";
import { SettingsPanel } from "../settings/SettingsPanel";
import type { CodeSymbol, GuideMessage, Hint } from "../types";
import { advice, lookingUp, type Answer } from "./answer";
import type { CodeLinks, Near } from "./names";
import { Rendered, Short } from "./Rendered";
import { useAnswer } from "./useAnswer";

export interface GuideCommands {
  explain: () => void;
  ask: () => void;
}

interface Props {
  api: Api;
  /** False while the code analysis runs: the guide would know too little. */
  ready: boolean;
  /** The declaration around the cursor. */
  symbol: CodeSymbol | null;
  trail: string[];
  place: { path: string; line: number } | null;
  onOpen: (path: string, line: number) => void;
  links: CodeLinks;
  /** Reports the hints that come with the overview. */
  onHints: (h: Hint[]) => void;
  /** Those the reviewer has not dealt with yet. */
  hints: Hint[];
  commands: React.RefObject<GuideCommands | null>;
}

/** A message and what the cursor was at when it was asked. */
type Said = GuideMessage & { near: Near };

const change: Near = {};

/** The right panel: the change as a whole, the code at the cursor, a conversation. */
export function GuidePanel({ api, ready, symbol, trail, place, onOpen, links, onHints, hints, commands }: Props) {
  const overview = useAnswer(api);
  const explained = useAnswer(api);
  const chat = useAnswer(api);
  const [messages, setMessages] = useState<Said[]>([]);
  const [draft, setDraft] = useState("");
  const [settings, setSettings] = useState(false);
  const [showOverview, setShowOverview] = useState(true);
  const input = useRef<HTMLTextAreaElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const here = useRef<HTMLElement>(null);

  // The overview prepares itself; it is cached, so it costs something once per change.
  const askOverview = overview.ask;
  const start = useCallback(async () => {
    const known = await askOverview({ kind: "overview", cachedOnly: true });
    if (known?.state === "idle") await askOverview({ kind: "overview" });
  }, [askOverview]);
  useEffect(() => {
    if (ready) void start();
  }, [ready, start]);

  const found = overview.answer.hints;
  useEffect(() => onHints(found), [found, onHints]);

  // An explanation costs something each time, so only an earlier one shows up by itself.
  const id = symbol?.id ?? null;
  const askExplain = explained.ask;
  useEffect(() => {
    if (ready && id) void askExplain({ kind: "explain", symbol: id, cachedOnly: true });
    else explained.stop();
  }, [ready, id, askExplain]); // eslint-disable-line react-hooks/exhaustive-deps

  const explain = useCallback((again = false) => id && void askExplain({ kind: "explain", symbol: id, again }), [id, askExplain]);

  const send = async () => {
    const text = draft.trim();
    if (!text || chat.answer.state === "running") return;
    const near: Near = { symbol: id ?? undefined };
    const next: Said[] = [...messages, { role: "user", text, near }];
    setMessages(next);
    setDraft("");
    const a = await chat.ask({ kind: "chat", symbol: id ?? undefined, trail, path: place?.path, line: place?.line, messages: next.map(({ role, text }) => ({ role, text })) });
    if (a?.state === "done") setMessages((m) => [...m, { role: "guide", text: a.text, near }]);
  };
  const stopChat = () => {
    if (chat.answer.text) setMessages((m) => [...m, { role: "guide", text: chat.answer.text + " …", near: m[m.length - 1]?.near ?? change }]);
    chat.stop();
  };
  // Follow the conversation, unless the reviewer has scrolled away from its end.
  const atEnd = useRef(true);
  useEffect(() => {
    if (messages[messages.length - 1]?.role === "user" && chat.answer.text === "") atEnd.current = true; // just asked
    if (messages.length && atEnd.current) body.current?.scrollTo({ top: body.current.scrollHeight });
  }, [messages, chat.answer.text]);

  commands.current = {
    explain: () => {
      setSettings(false);
      explain();
      here.current?.scrollIntoView({ block: "nearest" }); // a long conversation may hide it
    },
    ask: () => {
      setSettings(false);
      setTimeout(() => input.current?.focus()); // after the field is back
    },
  };

  if (settings)
    return (
      <div className="guide">
        <div className="guide-head">
          <span className="panel-title">Guide settings</span>
          <button onClick={() => setSettings(false)}>Done</button>
        </div>
        <SettingsPanel
          api={api}
          onSaved={() => {
            void start();
            if (id) void askExplain({ kind: "explain", symbol: id, cachedOnly: true });
          }}
        />
      </div>
    );

  const openSettings = () => setSettings(true);
  const view = (a: Answer, near: Near, retry?: () => void) => <AnswerView a={a} near={near} links={links} onOpen={onOpen} onSettings={openSettings} onRetry={retry} />;
  const again = (a: Answer, f: () => void) =>
    a.state === "done" && (
      <button className="guide-small" onClick={f} title="Ask again">
        ↻
      </button>
    );

  return (
    <div className="guide">
      <div className="guide-head">
        <span className="panel-title">Guide</span>
        <button onClick={openSettings} title="Model and languages">
          Settings
        </button>
      </div>
      <div
        className="guide-body"
        ref={body}
        onScroll={(e) => {
          const b = e.currentTarget;
          atEnd.current = b.scrollHeight - b.scrollTop - b.clientHeight < 30;
        }}
      >
        <section>
          <div className="guide-title">
            <button className="guide-toggle" onClick={() => setShowOverview(!showOverview)} aria-expanded={showOverview}>
              {showOverview ? "▾" : "▸"} This change
            </button>
            {again(overview.answer, () => void askOverview({ kind: "overview", again: true }))}
          </div>
          {showOverview && (ready ? view(overview.answer, change, () => void start()) : <div className="guide-wait">After the code is indexed…</div>)}
          {showOverview && hints.length > 0 && (
            <div className="guide-hints">
              <b>Look here</b>
              {hints.map((h) => (
                <button key={h.id} onClick={() => onOpen(h.path, h.line)} title={`${h.path}:${h.line}`}>
                  <span className="hint-mark">{h.kind === "question" ? "?" : "⚠"}</span> <span className="guide-place">{`${baseName(h.path)}:${h.line}`}</span> <Short text={h.text} />
                </button>
              ))}
            </div>
          )}
        </section>

        {symbol && (
          <section ref={here}>
            <div className="guide-title">
              <span className="guide-symbol" title={symbol.signature}>
                {symbolLabel(symbol)}
              </span>
              {again(explained.answer, () => explain(true))}
            </div>
            {explained.answer.state === "idle" ? (
              <button onClick={() => explain()} title={keysOf("explain")} disabled={!ready}>
                Explain
              </button>
            ) : (
              view(explained.answer, { symbol: symbol.id }, () => explain())
            )}
          </section>
        )}

        {messages.length > 0 && (
          <section>
            <div className="guide-title">
              <span>Conversation</span>
              <button
                className="guide-small"
                onClick={() => {
                  chat.stop();
                  setMessages([]);
                }}
              >
                Clear
              </button>
            </div>
            {messages.map((m, i) =>
              m.role === "user" ? (
                <div key={i} className="guide-question">
                  {m.text}
                </div>
              ) : (
                <div key={i} className="guide-answer">
                  <Rendered text={m.text} onOpen={onOpen} links={links} near={m.near} />
                </div>
              ),
            )}
            {(chat.answer.state === "running" || chat.answer.state === "error") && view(chat.answer, messages[messages.length - 1].near)}
          </section>
        )}
      </div>
      <form
        className="guide-ask"
        onSubmit={(e) => {
          e.preventDefault();
          void send();
        }}
      >
        <textarea
          ref={input}
          rows={2}
          value={draft}
          placeholder={symbol ? `Ask about ${symbolLabel(symbol)} (${keysOf("ask")})` : `Ask about the change (${keysOf("ask")})`}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              void send();
            } else if (e.key === "Escape") {
              e.currentTarget.blur();
            }
          }}
        />
        {chat.answer.state === "running" ? (
          <button type="button" onClick={stopChat}>
            Stop
          </button>
        ) : (
          <button type="submit" disabled={!draft.trim()}>
            Ask
          </button>
        )}
      </form>
    </div>
  );
}

function AnswerView({ a, near, links, onOpen, onSettings, onRetry }: { a: Answer; near: Near; links: CodeLinks; onOpen: Props["onOpen"]; onSettings: () => void; onRetry?: () => void }) {
  const help = a.state === "error" ? advice(a.problem, a.detail) : null;
  return (
    <div className="guide-answer" aria-busy={a.state === "running"}>
      {a.text && <Rendered text={a.text} onOpen={onOpen} links={links} near={near} />}
      {a.state === "running" && (!a.text || a.tool !== null) && <div className="guide-wait" role="status">{lookingUp(a.tool)}</div>}
      {help && (
        <div className="guide-problem">
          <div>{help.text}</div>
          {help.command && <code className="settings-command">{help.command}</code>}
          <span className="settings-actions">
            {help.settings && <button onClick={onSettings}>Open settings</button>}
            {onRetry && <button onClick={onRetry}>Try again</button>}
          </span>
        </div>
      )}
    </div>
  );
}
