import { useCallback, useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { advice } from "../guide/answer";
import { plainLanguage } from "../settings/settings";
import type { Comment, ReportTranslation } from "../types";

interface Props {
  api: Api;
  comments: Comment[];
  fileName: string;
}

/** GitLab-ready text for one comment. */
export function gitlabText(c: Comment): string {
  return `**${c.kind}** \`${c.path}:${c.line}\`\n\n${c.body.trim()}\n`;
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
  }
}

export function ReportTab({ api, comments, fileName }: Props) {
  const [original, setOriginal] = useState("");
  const [copied, setCopied] = useState<string | null>(null);
  const [translation, setTranslation] = useState<ReportTranslation | null>(null);
  const [translated, setTranslated] = useState(false); // which tab is open
  const [busy, setBusy] = useState(false);
  const latest = useRef(0);
  useEffect(() => {
    api.reportMd().then(setOriginal).catch((e) => setOriginal(`Failed to load report: ${e.message ?? e}`));
  }, [api, comments]);

  /** Only with ask the model gets to work. */
  const load = useCallback(
    async (ask: boolean) => {
      const n = ++latest.current;
      setBusy(ask);
      const t = await api.reportTranslation(ask).catch((e) => ({ problem: "failed", detail: String(e.message ?? e) }));
      if (n !== latest.current) return;
      setBusy(false);
      setTranslation((old) => ("markdown" in t ? t : old && { ...old, ...t }));
    },
    [api],
  );
  useEffect(() => void load(false), [load, comments]); // what is translated already is free

  const language = translation?.language ? plainLanguage(translation.language) : "";
  const shown = translated && translation && language ? translation : null;
  const md = shown ? shown.markdown : original;
  const bodyOf = (c: Comment) => shown?.bodies[c.id] ?? c.body;
  const open = () => {
    setTranslated(true);
    if (translation?.missing) void load(true);
  };
  const help = shown?.problem ? advice(shown.problem, shown.detail ?? "") : null;

  const flash = (id: string) => {
    setCopied(id);
    setTimeout(() => setCopied((c) => (c === id ? null : c)), 1200);
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([md], { type: "text/markdown" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = shown ? fileName.replace(/\.md$/, `.${shown.language}.md`) : fileName;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="report">
      <div className="report-tools">
        {language && comments.length > 0 && (
          <span className="report-languages" role="tablist">
            <button role="tab" aria-selected={!shown} onClick={() => setTranslated(false)}>
              As written
            </button>
            <button role="tab" aria-selected={!!shown} onClick={open} title={translation?.missing ? "The guide translates the comments when you open this" : undefined}>
              {language}
            </button>
          </span>
        )}
        <button onClick={() => copy(md).then(() => flash("all"))}>{copied === "all" ? "Copied ✓" : "Copy all"}</button>
        <button onClick={download}>Download .md</button>
      </div>
      {shown && (busy || shown.missing > 0) && (
        <div className="report-note" role="status">
          {busy ? (
            `Translating ${shown.missing} ${shown.missing === 1 ? "comment" : "comments"}…`
          ) : (
            <>
              {help && `${help.text}${help.command ? ` ${help.command}` : ""} `}
              {`${shown.missing} ${shown.missing === 1 ? "comment is" : "comments are"} not translated yet. `}
              <button onClick={() => void load(true)}>Translate</button>
            </>
          )}
        </div>
      )}
      <div className="report-body">
        <pre className="report-md">{md}</pre>
        {comments.length > 0 && (
          <div className="report-items">
            <div className="panel-title">Copy for GitLab</div>
            {comments.map((c) => (
              <div key={c.id} className="report-item">
                <span className={`kind-badge kind-${c.kind}`}>{c.kind}</span>
                <span className="cp-line">{c.path}:{c.line}</span>
                <button onClick={() => copy(gitlabText({ ...c, body: bodyOf(c) })).then(() => flash(String(c.id)))}>
                  {copied === String(c.id) ? "Copied ✓" : "Copy"}
                </button>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
