import type { ModuleInfo } from "../types";

export type Filter = "all" | "on" | "off" | "own";

const fits = (m: ModuleInfo, f: Filter, changes: Record<string, boolean>) => f === "all" || (f === "own" ? !!m.own : isOn(m, changes) === (f === "on"));

export const countOf = (all: ModuleInfo[], f: Filter, changes: Record<string, boolean>) => all.filter((m) => fits(m, f, changes)).length;

/** Whether a module is on, with the changes that are not applied yet. */
export const isOn = (m: ModuleInfo, changes: Record<string, boolean>) => changes[m.id] ?? m.on;

const words = (m: ModuleInfo) => [m.name, m.tag, m.description, ...m.libraries, ...m.looksFor, ...m.found.map((f) => f.label)].join("\n").toLowerCase();

/** Modules that fit the search and the filter: those used in this review first, the most productive on top. */
export function arrange(all: ModuleInfo[], query: string, filter: Filter, changes: Record<string, boolean>): { used: ModuleInfo[]; rest: ModuleInfo[] } {
  const parts = query.toLowerCase().split(/\s+/).filter(Boolean);
  const fit = all.filter((m) => fits(m, filter, changes) && parts.every((p) => words(m).includes(p)));
  const finds = (m: ModuleInfo) => m.total > 0 || m.unseen.length > 0 || !!m.failed;
  // A wrapper and the library behind it stay together, whichever of them finds something.
  const families = new Set(fit.filter((m) => finds(m) && fit.some((x) => x.own && x.tag === m.tag)).map((m) => m.tag));
  const here = (m: ModuleInfo) => finds(m) || families.has(m.tag);
  return {
    used: fit.filter(here).sort((a, b) => b.total - a.total || a.name.localeCompare(b.name)),
    rest: fit.filter((m) => !here(m)).sort((a, b) => a.name.localeCompare(b.name)),
  };
}

/** Modules of one protocol follow each other, such as those for Kafka: the library and wrappers around it. */
export function families(list: ModuleInfo[]): { tag: string; modules: ModuleInfo[] }[] {
  const out: { tag: string; modules: ModuleInfo[] }[] = [];
  for (const m of list) {
    const known = out.find((f) => f.tag === m.tag);
    if (known) known.modules.push(m);
    else out.push({ tag: m.tag, modules: [m] });
  }
  for (const f of out) f.modules.sort((a, b) => Number(!!a.own) - Number(!!b.own));
  return out;
}

/** Why what was found is, or is not, among the routes; draft: the module is not on yet. */
export function leadsText(total: number, leads: number, draft = false): string {
  if (total === 0) return "";
  if (draft && leads > 0) return leads === total ? "Once it is on, Routes will show " + (total === 1 ? "it." : "all of them.") : `Once it is on, Routes will show ${leads} of them: those that lead to this change.`;
  if (leads === total) return total === 1 ? "It leads to this change and is in Routes." : "All of them lead to this change and are in Routes.";
  const rest = "Routes shows only what leads to the changed code.";
  if (leads === 0) return `${total === 1 ? "It does not lead" : "None of them leads"} to this change, so ${total === 1 ? "it is" : "they are"} not in Routes. ${rest}`;
  return `${leads} of ${total} ${leads === 1 ? "leads" : "lead"} to this change and ${leads === 1 ? "is" : "are"} in Routes. ${rest}`;
}

/** Turns a switch; switching back is no change. */
export function toggle(changes: Record<string, boolean>, m: ModuleInfo): Record<string, boolean> {
  const { [m.id]: _, ...rest } = changes;
  const next = !isOn(m, changes);
  return next === m.on ? rest : { ...rest, [m.id]: next };
}

/** How many routes wait for an update: changes here, and earlier ones that were saved but not applied. */
export const pendingCount = (all: ModuleInfo[], changes: Record<string, boolean>) => all.filter((m) => !m.own?.problem && isOn(m, changes) !== m.used).length;

export const offList = (all: ModuleInfo[], changes: Record<string, boolean>) => all.filter((m) => !m.own?.problem && !isOn(m, changes)).map((m) => m.id);
