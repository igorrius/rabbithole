import { useEffect, useState } from "react";
import type { Api } from "../api";
import type { Comment } from "../types";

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
  const [md, setMd] = useState("");
  const [copied, setCopied] = useState<string | null>(null);
  useEffect(() => {
    api.reportMd().then(setMd).catch((e) => setMd(`Failed to load report: ${e.message ?? e}`));
  }, [api, comments]);

  const flash = (id: string) => {
    setCopied(id);
    setTimeout(() => setCopied((c) => (c === id ? null : c)), 1200);
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([md], { type: "text/markdown" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = fileName;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="report">
      <div className="report-tools">
        <button onClick={() => copy(md).then(() => flash("all"))}>{copied === "all" ? "Copied ✓" : "Copy all"}</button>
        <button onClick={download}>Download .md</button>
      </div>
      <div className="report-body">
        <pre className="report-md">{md}</pre>
        {comments.length > 0 && (
          <div className="report-items">
            <div className="panel-title">Copy for GitLab</div>
            {comments.map((c) => (
              <div key={c.id} className="report-item">
                <span className={`kind-badge kind-${c.kind}`}>{c.kind}</span>
                <span className="cp-line">{c.path}:{c.line}</span>
                <button onClick={() => copy(gitlabText(c)).then(() => flash(String(c.id)))}>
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
