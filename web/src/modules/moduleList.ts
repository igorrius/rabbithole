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
  const here = (m: ModuleInfo) => m.total > 0 || m.unseen.length > 0 || !!m.failed;
  return {
    used: fit.filter(here).sort((a, b) => b.total - a.total || a.name.localeCompare(b.name)),
    rest: fit.filter((m) => !here(m)).sort((a, b) => a.name.localeCompare(b.name)),
  };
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
