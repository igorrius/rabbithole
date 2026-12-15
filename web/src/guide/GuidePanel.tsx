import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { keysOf } from "../keys";
import { baseName, symbolLabel } from "../nav/symbols";
import { SettingsPanel } from "../settings/SettingsPanel";
import type { CodeSymbol, Hint } from "../types";
import type { Fragment } from "../pick/fragment";
import { AnswerView } from "./AnswerView";
import { Composer } from "./Composer";
import { hintMark } from "./hints";
import type { CodeLinks, Near } from "./names";
import { Short } from "./Rendered";
import { TaskSection } from "./TaskSection";
import { ThreadCard } from "./ThreadCard";
import { asked, explained, moduleThread, question, splitThreads, type Thread } from "./threads";
import { madeWith } from "./answer";
import { useAnswer } from "./useAnswer";
import { useThreads } from "./useThreads";
import { Gear } from "../nav/Gear";

export interface GuideCommands {
  explain: () => void;
  ask: () => void;
  /** Lets the guide write an entry point module, or change one. */
  writeModule: (text: string, title: string, module?: string) => void;
  /** Starts a thread about a piece of code. */
  askAbout: (text: string, f: Fragment, path: string, within: CodeSymbol | null) => void;
}

interface Props {
  api: Api;
  /** False while the code analysis runs: the guide would know too little. */
  ready: boolean;
  /** The commit under review. */
  head: string;
  /** The declaration around the cursor. */
  symbol: CodeSymbol | null;
  trail: string[];
  place: { path: string; line: number } | null;
  onOpen: (path: string, line: number) => void;
  links: CodeLinks;
  showOverview: boolean;
  onShowOverview: (on: boolean) => void;
  /** An answer about a module has come: there may be a draft. */
  onModuleAnswer: () => void;
  /** Reports whether the guide is set up to answer. */
  onUsable: (on: boolean) => void;
  /** Reports the hints that come with the overview. */
  onHints: (h: Hint[]) => void;
  /** Those the reviewer has not dealt with yet. */
  hints: Hint[];
  commands: React.RefObject<GuideCommands | null>;
}

const change: Near = {};

/** The right panel: the change as a whole, conversations, the archive of read ones. */
export function GuidePanel({ api, ready, head, symbol, trail, place, onOpen, links, showOverview, onShowOverview, onModuleAnswer, onUsable, onHints, hints, commands }: Props) {
  const overview = useAnswer(api);
  const { threads, live, save, ask, stop, remove } = useThreads(api);
  const [settings, setSettings] = useState(false);
  const [showArchive, setShowArchive] = useState(false);
  const input = useRef<HTMLTextAreaElement>(null);
  const body = useRef<HTMLDivElement>(null);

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

  const usable = !["not-set-up", "no-model", "not-installed"].includes(overview.answer.problem);
  useEffect(() => onUsable(usable), [usable, onUsable]);

  const writing = threads.filter((t) => t.kind === "module" && live[t.id]?.state === "running").length;
  const before = useRef(0);
  useEffect(() => {
    if (writing < before.current) onModuleAnswer();
    before.current = writing;
  }, [writing, onModuleAnswer]);

  // A thread that was just started or asked for comes into view.
  const [wanted, setWanted] = useState<{ id: string } | null>(null);
  useEffect(() => {
    if (wanted && !settings) body.current?.querySelector(`[data-thread="${wanted.id}"]`)?.scrollIntoView({ block: "start" });
  }, [wanted, settings]);

  const begin = () => ({ id: crypto.randomUUID(), head, now: Date.now() });
  const existing = symbol && threads.find((t) => t.kind === "explain" && t.symbol === symbol.id && t.head === head);
  const explain = () => {
    if (!symbol || !ready) return;
    if (existing) {
      if (existing.closed || existing.read) save({ ...existing, closed: false, read: false });
      setWanted({ id: existing.id });
      return;
    }
    const t = explained({ ...begin(), symbol });
    void ask(t);
    setWanted({ id: t.id });
  };
  const askNew = (text: string, about: Partial<Parameters<typeof question>[0]> = {}) => {
    const t = question({ ...begin(), text, symbol, trail, place, ...about });
    void ask(t);
    setWanted({ id: t.id });
  };

  commands.current = {
    explain: () => {
      setSettings(false);
      explain();
    },
    ask: () => {
      setSettings(false);
      setTimeout(() => input.current?.focus()); // after the field is back
    },
    writeModule: (text, title, module) => {
      setSettings(false);
      const t = moduleThread({ ...begin(), text, title, module });
      void ask(t);
      setWanted({ id: t.id });
    },
    askAbout: (text, f, path, within) => {
      setSettings(false);
      askNew(text, { symbol: within, place: { path, line: f.from.line }, fragment: { text: f.text, symbol: f.symbol } });
    },
  };

  if (settings)
    return (
      <div className="guide">
        <div className="guide-head">
          <span className="panel-title">Guide settings</span>
          <button className="panel-button" onClick={() => setSettings(false)}>
            Done
          </button>
        </div>
        <SettingsPanel api={api} onSaved={() => void start()} />
      </div>
    );

  const openSettings = () => setSettings(true);
  const card = (t: Thread) => (
    <ThreadCard
      key={t.id}
      thread={t}
      live={live[t.id]}
      old={t.head !== head}
      links={links}
      onOpen={onOpen}
      onSettings={openSettings}
      onToggle={() => save({ ...t, closed: !t.closed })}
      onRead={(read) => save({ ...t, read, closed: read })}
      onReply={(text) => void ask(asked(t, text, Date.now()))}
      onRetry={() => void ask(t.kind === "explain" && t.messages.length === 1 ? { ...t, head, messages: [] } : t, t.messages.length === 1 && t.kind === "explain")}
      onStop={() => stop(t.id, live[t.id]?.text ?? "")}
      onDelete={() => remove(t.id)}
    />
  );
  const note = madeWith(overview.answer.outdated);
  const { open, archive } = splitThreads(threads);

  return (
    <div className="guide">
      <div className="guide-head">
        <span className="panel-title">Guide</span>
        <button className="panel-button" onClick={openSettings} title="Model and languages of the guide">
          <Gear /> Settings
        </button>
      </div>
      <div className="guide-body" ref={body}>
        <section>
          <div className="guide-title">
            <button className="guide-toggle" onClick={() => onShowOverview(!showOverview)} aria-expanded={showOverview}>
              {showOverview ? "▾" : "▸"} This change
            </button>
            {overview.answer.state === "done" && (
              <button className="guide-small" onClick={() => void askOverview({ kind: "overview", again: true })} title="Ask again">
                ↻
              </button>
            )}
          </div>
          {showOverview && note && (
            <div className="guide-note">
              {note}{" "}
              <button className="guide-link" onClick={() => void askOverview({ kind: "overview", again: true })}>
                Make a new one
              </button>
            </div>
          )}
          {showOverview &&
            (ready ? (
              <AnswerView a={overview.answer} near={change} links={links} onOpen={onOpen} onSettings={openSettings} onRetry={() => void start()} />
            ) : (
              <div className="guide-wait">After the code is indexed…</div>
            ))}
          {showOverview && hints.length > 0 && (
            <div className="guide-hints">
              <b>Look here</b>
              {hints.map((h) => (
                <button key={h.id} className={`hint-${h.kind}`} onClick={() => onOpen(h.path, h.line)} title={`${h.path}:${h.line}`}>
                  <span className="hint-mark">{hintMark[h.kind]}</span> <span className="guide-place">{`${baseName(h.path)}:${h.line}`}</span> <Short text={h.text} />
                </button>
              ))}
            </div>
          )}
        </section>
        <TaskSection api={api} ready={ready} links={links} onOpen={onOpen} onSettings={openSettings} />
        {open.map(card)}
        {archive.length > 0 && (
          <section className="archive">
            <button className="guide-toggle" onClick={() => setShowArchive(!showArchive)} aria-expanded={showArchive}>
              {showArchive ? "▾" : "▸"} Archive ({archive.length})
            </button>
            {showArchive && archive.map(card)}
          </section>
        )}
      </div>
      {symbol && (
        <div className="guide-here">
          <span className="guide-symbol" title={symbol.signature}>
            {symbolLabel(symbol)}
          </span>
          <button onClick={explain} disabled={!ready} title={keysOf("explain")}>
            {existing ? "Show explanation" : "Explain"}
          </button>
        </div>
      )}
      <Composer ref={input} rows={2} onSend={(text) => askNew(text)} placeholder={symbol ? `Ask about ${symbolLabel(symbol)}` : `Ask about the change`} />
    </div>
  );
}
