import type { Analysis } from "../types";

const STAGES: Record<string, string> = {
  cache: "looking for a saved index",
  export: "reading the commit",
  load: "listing packages, downloading missing modules",
  check: "checking packages",
  graph: "building the call graph",
};

/** One line about the state of the code analysis. now is in Unix milliseconds. */
export function analysisText(a: Analysis, now: number): string {
  if (a.state === "ready") return `${a.cached ? "Saved index loaded" : "Indexed"} in ${(a.tookMs / 1000).toFixed(1)} s`;
  if (a.state === "failed") return `Not indexed: ${a.error}`;
  const stage = STAGES[a.stage];
  const seconds = a.startedAt > 0 ? Math.floor((now - a.startedAt) / 1000) : 0;
  return [stage ? `Indexing: ${stage}` : "Indexing the code", a.total > 0 ? `, ${a.done} of ${a.total}` : "", seconds >= 1 ? ` · ${seconds} s` : ""].join("");
}
