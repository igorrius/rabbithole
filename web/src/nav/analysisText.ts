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
  if (a.state === "ready" && a.mode === "structure") return `Code read in ${(a.tookMs / 1000).toFixed(1)} s`;
  if (a.state === "ready") return `${a.cached ? "Saved index loaded" : "Indexed"} in ${(a.tookMs / 1000).toFixed(1)} s`;
  if (a.state === "failed") return `Not indexed: ${a.error}`;
  const stage = STAGES[a.stage];
  const seconds = a.startedAt > 0 ? Math.floor((now - a.startedAt) / 1000) : 0;
  return [stage ? `Indexing: ${stage}` : "Indexing the code", a.total > 0 ? `, ${a.done} of ${a.total}` : "", seconds >= 1 ? ` · ${seconds} s` : ""].join("");
}

/** Whether something is wrong with the code itself, or only not all of it could be followed. */
export const isBroken = ({ mode, problems }: Pick<Analysis, "mode" | "problems">): boolean => mode === "ast" || (mode === "partial" && (problems.length === 0 || problems.some((p) => !p.kind)));

/** Why routes may be incomplete, or "" if they are not. */
export function incompleteText(a: Pick<Analysis, "mode" | "problems">): string {
  if (a.mode === "ast") return "⚠ The code could not be type-checked: no call graph.";
  if (a.mode !== "partial") return "";
  if (isBroken(a)) return `⚠ Some code does not compile${a.problems.some((p) => p.kind === "calls") ? ", and some calls could not be followed" : ""}: routes may be incomplete.`;
  if (a.problems.some((p) => p.kind === "libraries")) return "Some libraries are missing or out of date on this computer, so some calls could not be followed: a few routes may be missing.";
  return "Some calls could not be followed: a few routes may be missing.";
}

/** Languages of the change whose program is not installed: "PHP and Python", or "". */
export const withoutProgram = (problems: Analysis["problems"]): string => problems.filter((p) => p.kind === "program").map((p) => p.package).join(" and ");
