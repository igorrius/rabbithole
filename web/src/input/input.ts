import type { InputEnd, InputStep, InputValue } from "../types";

/** What is known about a value before one looks at its checks, in a few words. */
export function verdict(v: InputValue): { text: string; tone: "bad" | "warn" | "" } {
  const strong = v.checks.some((c) => !c.weak);
  if (v.ends.some((e) => e.text)) return strong ? { text: "part of the SQL text, compared before", tone: "warn" } : { text: "part of the SQL text, not compared with anything", tone: "bad" };
  if (v.kind) return { text: `can only be: ${v.kind}`, tone: "" };
  if (v.ruled) return { text: "a tag of the field has a rule", tone: "" };
  if (strong) return { text: "", tone: "" };
  return v.checks.length ? { text: "only checked for being empty", tone: "warn" } : { text: "nothing checks it", tone: "warn" };
}

/** Where values end, each statement once; the ways of one that several lead to are the same to a reader. */
export function endsOf(v: InputValue): InputEnd[] {
  const seen = new Set<string>();
  return v.ends.filter((e) => {
    const key = `${e.sql} ${e.text ?? false}`;
    return !seen.has(key) && seen.add(key);
  });
}

/** Steps without those that stay in the line of the one before. */
export const wayOf = (steps: InputStep[]): InputStep[] => steps.filter((s, i) => i === 0 || s.line !== steps[i - 1].line || s.symbol.loc.path !== steps[i - 1].symbol.loc.path);

export const countValues = (routes: { values: unknown[] }[]): number => routes.reduce((n, r) => n + r.values.length, 0);
