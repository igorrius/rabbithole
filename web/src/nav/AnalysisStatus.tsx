import { useEffect, useRef, useState } from "react";
import type { Analysis } from "../types";
import { analysisText } from "./analysisText";

const SHOW_RESULT = 8000;

/** Tells in the header that indexing is still going on, and for a moment that it has ended. */
export function AnalysisStatus({ analysis }: { analysis: Analysis }) {
  const { state, startedAt } = analysis;
  const running = state === "running" && startedAt > 0;
  const [now, setNow] = useState(Date.now());
  const [justEnded, setJustEnded] = useState(false);
  const waited = useRef(false);

  useEffect(() => {
    if (running) {
      waited.current = true;
      const t = setInterval(() => setNow(Date.now()), 500);
      return () => clearInterval(t);
    }
    if (state !== "ready" || !waited.current) return;
    setJustEnded(true);
    const t = setTimeout(() => setJustEnded(false), SHOW_RESULT);
    return () => clearTimeout(t);
  }, [running, state]);

  if (state === "failed") {
    return (
      <span className="warning" title={analysis.error}>
        ⚠ {analysisText(analysis, now)}
      </span>
    );
  }
  if (running) {
    const part = analysis.total > 0 ? analysis.done / analysis.total : 0;
    return (
      <span className="indexing" role="status" title="The diff is ready to read. Routes, navigation and surrounding code appear when indexing ends.">
        <span className="indexing-bar" style={{ width: `${part * 100}%` }} />
        <span className="spinner" />
        {analysisText(analysis, now)}
      </span>
    );
  }
  return justEnded ? (
    <span className="indexing done" role="status">
      ✓ {analysisText(analysis, now)}: routes and navigation are ready
    </span>
  ) : null;
}
