import type { BehaviorRoute, Effect } from "../types";

/** Entry points with the same difference. */
export interface Group {
  status: BehaviorRoute["status"];
  routes: BehaviorRoute[];
  gained: Effect[];
  lost: Effect[];
}

const ORDER = ["message", "service", "program", "mail", "file", "database", "cache", "library", "setting"];
const onlyReads = (e: Effect) => e.kind === "setting" || e.text.startsWith("reads ");
const weight = (e: Effect) => (onlyReads(e) ? 100 : 0) + ORDER.indexOf(e.kind);
const sorted = (list: Effect[]) => [...list].sort((a, b) => weight(a) - weight(b));

export function groupsOf(routes: BehaviorRoute[]): Group[] {
  const out = new Map<string, Group>();
  for (const r of routes) {
    const texts = (list: Effect[]) => list.map((e) => `${e.kind} ${e.text}`).sort();
    const key = JSON.stringify(r.status === "changed" ? [r.entry.kind, texts(r.gained), texts(r.lost)] : [r.status, r.entry.kind, r.entry.label]);
    const g = out.get(key);
    if (g) g.routes.push(r);
    else out.set(key, { status: r.status, routes: [r], gained: sorted(r.gained), lost: sorted(r.lost) });
  }
  return [...out.values()];
}

const READS_SHOWN = 2;

/** Everything that changes something, and the first of what is only read; more is how many are left out. */
export function shortened(list: Effect[]): { shown: Effect[]; more: number } {
  const acts = list.filter((e) => !onlyReads(e)).length;
  const more = list.length - acts - READS_SHOWN;
  return more > READS_SHOWN ? { shown: list.slice(0, acts + READS_SHOWN), more } : { shown: list, more: 0 };
}
