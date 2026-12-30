import { useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { allLanguages, levelText } from "../languages";
import type { LanguageTool } from "../types";

const LEVELS = [1, 2, 3];

const megabytes = (n: number) => `${Math.round(n / 1e6)} MB`;

/** How much is known of the code in each programming language, and the programs for it. */
export function Languages({ api, inView, onInstalled }: { api: Api; /** Scroll here. */ inView?: boolean; onInstalled: () => Promise<void> }) {
  const [tools, setTools] = useState<LanguageTool[]>([]);
  const [asking, setAsking] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [indexing, setIndexing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const section = useRef<HTMLElement>(null);
  useEffect(() => {
    if (inView) section.current?.scrollIntoView({ block: "start" });
  }, [inView, tools]);
  useEffect(() => {
    api.tools().then(setTools).catch(() => setTools([]));
  }, [api]);

  const install = async (t: LanguageTool) => {
    setBusy(t.tool.id);
    setError(null);
    try {
      await api.installTool(t.tool.id);
      setIndexing(true);
      await onInstalled();
    } catch (e) {
      setError(String((e as Error).message ?? e));
      setBusy(null);
      setIndexing(false);
    }
  };

  return (
    <section ref={section} className="code-languages" aria-label="Programming languages">
      <div className="settings-title">Programming languages</div>
      {allLanguages().map((l) => {
        const t = tools.find((x) => x.language === l.id);
        return (
          <div key={l.id} className="code-language">
            <span className="code-language-name" title={l.extensions.join(" ")}>
              {l.name}
            </span>
            <span className="code-language-level" title={`Level ${l.level} of ${LEVELS.length}`}>
              {LEVELS.map((n) => (n <= l.level ? "●" : "○")).join("")}
            </span>
            <span className="code-language-text">
              {levelText(l.level)}
              {l.experimental && <span title="Not yet tried on many real projects"> (experimental)</span>}
            </span>
            {t && (
              <span className="code-language-tool">
                {t.found ? (
                  <span title={t.found.path}>
                    {t.tool.name} {t.found.version}, {t.found.from === "rabbithole" ? "installed by rabbithole" : t.found.from === "path" ? "from PATH" : "from the settings"}
                  </span>
                ) : asking === t.tool.id && t.package ? (
                  <span className="code-language-ask">
                    Download {t.tool.name} {t.tool.version} ({megabytes(t.package.size)} unpacked) from <span className="code-language-url">{t.package.url}</span> into the directory of rabbithole?{" "}
                    <button type="button" disabled={busy !== null} onClick={() => void install(t)}>
                      {busy === t.tool.id ? (indexing ? "Installed, indexing the code…" : "Installing…") : "Install"}
                    </button>{" "}
                    <button type="button" disabled={busy !== null} onClick={() => setAsking(null)}>
                      Cancel
                    </button>
                  </span>
                ) : (
                  <span className="settings-bad">
                    Without {t.tool.name} {t.tool.version.split(".")[0]} only the structure is known.{t.problem ? ` ${t.problem}` : ""}{" "}
                    {t.package && (
                      <button type="button" onClick={() => setAsking(t.tool.id)}>
                        Install…
                      </button>
                    )}
                  </span>
                )}
              </span>
            )}
          </div>
        );
      })}
      {error && <div className="comment-err">{error}</div>}
    </section>
  );
}
