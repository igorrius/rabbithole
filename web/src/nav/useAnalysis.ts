import { useEffect, useState } from "react";
import type { Api } from "../api";
import type { Analysis } from "../types";

const initial: Analysis = { state: "running", stage: "", done: 0, total: 0, startedAt: 0, tookMs: 0, cached: false, mode: "", languages: [], problems: [], unseen: [], error: "" };

/** Follows the background analysis until it is finished. */
export function useAnalysis(api: Api): Analysis {
  const [analysis, setAnalysis] = useState(initial);
  useEffect(() => {
    const es = new EventSource(api.analysisEventsUrl());
    es.onmessage = (e) => {
      const a = JSON.parse(e.data) as Analysis;
      setAnalysis(a);
      if (a.state !== "running") es.close();
    };
    es.onerror = () => {
      // The browser retries by itself unless the server refused the stream.
      if (es.readyState === EventSource.CLOSED) setAnalysis({ ...initial, state: "failed", error: "connection to rabbithole lost" });
    };
    return () => es.close();
  }, [api]);
  return analysis;
}
