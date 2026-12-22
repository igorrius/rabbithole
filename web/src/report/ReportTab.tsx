import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { STATUS, toConfirm } from "../comments/checks";
import { advice } from "../guide/answer";
import { bridge } from "../editor";
import { By } from "../guide/AnswerView";
import { copyWidth, copyWidthCookie, DEFAULT_COPY, parseCopyWidth } from "../layout/sizes";
import { Splitter } from "../layout/Splitter";
import { PathText } from "../nav/PathText";
import { plainLanguage } from "../settings/settings";
import type { Answerer, Comment, ReportTranslation } from "../types";
import { gitlabText, inReport } from "./gitlab";

interface Props {
  api: Api;
  comments: Comment[];
  fileName: string;
  /** Whether the guide can translate; without it only what is translated already is offered. */
  canTranslate: boolean;
  /** Show the comments as they were written and not in the language of the report. */
  asWritten: boolean;
  onAsWritten: (on: boolean) => void;
  /** Leads to the comments the guide takes for dealt with. */
  onConfirm: () => void;
  /** The merge request the comments can be sent to, or "". */
  request: string;
  /** Opens the window that shows what would be sent. */
  onSend: (translated: boolean) => void;
}

async function copy(text: string): Promise<boolean> {
  try {
    await bridge.copy(text);
    return true;
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    return ok;
  }
}

const count = (n: number) => `${n} ${n === 1 ? "comment" : "comments"}`;

export function ReportTab({ api, comments, fileName, canTranslate, asWritten, onAsWritten, onConfirm, request, onSend }: Props) {
  const [original, setOriginal] = useState("");
  const [copied, setCopied] = useState<string | null>(null);
  const [translation, setTranslation] = useState<ReportTranslation | null>(null);
  const [busy, setBusy] = useState(false);
  const [by, setBy] = useState<Answerer | null>(null);
  const latest = useRef(0);
  useEffect(() => {
    api.reportMd().then(setOriginal).catch((e) => setOriginal(`Failed to load report: ${e.message ?? e}`));
  }, [api, comments]);

  /** Only with ask the model gets to work. Resolves with null if something newer has started. */
  const load = useCallback(
    async (ask: boolean): Promise<ReportTranslation | null> => {
      const n = ++latest.current;
      setBusy(ask);
      if (ask) {
        setBy(null);
        api.who("chat").then(setBy, () => {}); // the fast model translates
      }
      const t = await api.reportTranslation(ask).catch((e) => ({ problem: "failed", detail: String(e.message ?? e) }));
      if (n !== latest.current) return null;
      setBusy(false);
      setTranslation((old) => ("markdown" in t ? t : old && { ...old, ...t }));
      return "markdown" in t ? t : null;
    },
    [api],
  );
  useEffect(() => void load(false), [load, comments]); // what is translated already is free

  const list = inReport(comments);
  const proposed = list.filter(toConfirm).length;
  const language = translation?.language && list.length > 0 && (canTranslate || translation.missing === 0) ? plainLanguage(translation.language) : "";
  const shown = !asWritten && translation && language ? translation : null;
  const missing = shown?.missing ?? 0;
  const md = shown ? shown.markdown : original;
  const help = shown?.problem ? advice(shown.problem, shown.detail ?? "") : null;

  /** Nothing leaves in the wrong language: what is not translated yet is translated first. */
  const take = async (use: (t: ReportTranslation | null) => unknown) => {
    const t = missing > 0 ? await load(true) : shown;
    if (missing > 0 && (!t || t.missing > 0)) return; // the note says why
    await use(t);
  };
  const copyAs = (id: string, text: (t: ReportTranslation | null) => string) =>
    take(async (t) => {
      if (!(await copy(text(t)))) return;
      setCopied(id);
      setTimeout(() => setCopied((c) => (c === id ? null : c)), 1500);
    });
  const download = () =>
    take((t) => {
      const name = t ? fileName.replace(/\.md$/, `.${t.language}.md`) : fileName;
      const text = t ? t.markdown : original;
      if (bridge.save(name, text)) return;
      const url = URL.createObjectURL(new Blob([text], { type: "text/markdown" }));
      const a = document.createElement("a");
      a.href = url;
      a.download = name;
      a.click();
      URL.revokeObjectURL(url);
    });
  const first = missing > 0 ? "Translate and " : "";
  const label = (id: string, text: string) => (copied === id ? "✓ Copied" : first ? first + text.toLowerCase() : text);

  const body = useRef<HTMLDivElement>(null);
  const items = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(() => parseCopyWidth(document.cookie));
  useEffect(() => {
    const t = setTimeout(() => (document.cookie = copyWidthCookie(width)), 200);
    return () => clearTimeout(t);
  }, [width]);

  return (
    <div className="report">
      <div className="report-tools">
        {language && (
          <span className="segments" role="tablist" aria-label="Language of the report">
            <button role="tab" aria-selected={!!shown} onClick={() => onAsWritten(false)}>
              {language}
            </button>
            <button role="tab" aria-selected={!shown} onClick={() => onAsWritten(true)}>
              As written
            </button>
          </span>
        )}
        <span className="report-actions">
          {request && list.length > 0 && (
            <button disabled={busy} onClick={() => void take((t) => onSend(!!t))} title="Choose what to send; nothing leaves before you confirm it">
              Send to {request}…
            </button>
          )}
          <button disabled={busy} onClick={() => void copyAs("all", (t) => (t ? t.markdown : original))}>
            {label("all", "Copy report")}
          </button>
          <button disabled={busy} onClick={() => void download()} title="Save as a Markdown file">
            Download
          </button>
        </span>
      </div>
      {shown && (busy || missing > 0) && (
        <div className="report-note" role="status">
          <span>
            {busy
              ? `Translating ${count(missing)} to ${language}…`
              : `${help ? `${[help.text, help.command].filter(Boolean).join(" ")} ` : ""}${count(missing)} not translated to ${language} yet.`}{" "}
            {busy && <By who={by} />}
          </span>
          {!busy && <button onClick={() => void load(true)}>Translate</button>}
        </div>
      )}
      {proposed > 0 && (
        <div className="report-note" role="status">
          <span>{`The guide thinks ${count(proposed)} may be dealt with. ${proposed === 1 ? "It stays" : "They stay"} in the report until you settle ${proposed === 1 ? "it" : "them"}.`}</span>
          <button onClick={onConfirm}>Look and settle</button>
        </div>
      )}
      <div className="report-body" ref={body}>
        <pre className="report-md">{md}</pre>
        {list.length > 0 && (
          <>
            <Splitter
              axis="x"
              after
              className="report-edge"
              label="Resize the list for GitLab"
              measure={() => items.current!.offsetWidth}
              onResize={(px) => setWidth(copyWidth(px, body.current!.clientWidth))}
              onReset={() => setWidth(undefined)}
            />
            <div className="report-items" ref={items} style={{ flexBasis: width ?? DEFAULT_COPY }}>
              <div className="panel-title">
                Copy for GitLab{language && (shown ? ` in ${language}` : " as written")}
              </div>
              {list.map((c) => {
                const text = shown?.bodies[c.id] ?? c.body;
                const id = String(c.id);
                return (
                  <div key={c.id} className="report-item">
                    <span className={`kind-badge kind-${c.kind}`}>{c.kind}</span>
                    <PathText path={`${c.path}:${c.line}`} />
                    <button disabled={busy} title={first ? "Translate and copy" : `Copy${shown ? ` in ${language}` : ""}`} onClick={() => void copyAs(id, (t) => gitlabText(c, t?.bodies[c.id] ?? c.body))}>
                      {copied === id ? "✓ Copied" : "Copy"}
                    </button>
                    <span className="report-text">{toConfirm(c) && <span className={`status status-${c.check!.status}`}>{STATUS[c.check!.status]} </span>}{text.split("\n")[0]}</span>
                  </div>
                );
              })}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
