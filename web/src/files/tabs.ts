/** The files above the editor. A tab where nothing was done closes itself once one goes on. */
export interface Tabs {
  open: string[];
  /** Files where the reviewer did something; their tabs stay until all is reviewed. */
  used: string[];
  /** Tabs kept with a double click; they stay in any case. */
  kept: string[];
}

export const noTabs: Tabs = { open: [], used: [], kept: [] };

type Done = (path: string) => boolean;

/** Whether the tab closes when one leaves the file. */
export const passing = (t: Tabs, path: string, done: Done) => !t.kept.includes(path) && (!t.used.includes(path) || done(path));

const only = (t: Tabs, open: string[]): Tabs => ({ open, used: t.used.filter((p) => open.includes(p)), kept: t.kept.filter((p) => open.includes(p)) });

/** Shows a file; the tabs one only passed through are gone. */
export function arrive(t: Tabs, path: string, done: Done): Tabs {
  const open = t.open.filter((p) => p === path || !passing(t, p, done));
  return only(t, open.includes(path) ? open : [...open, path]);
}

const add = (list: "used" | "kept") => (t: Tabs, path: string): Tabs => (t.open.includes(path) && !t[list].includes(path) ? { ...t, [list]: [...t[list], path] } : t);
export const use = add("used");
export const keep = add("kept");

export const shut = (t: Tabs, path: string): Tabs => only(t, t.open.filter((p) => p !== path));

/** Opens a file in a tab of its own right after the one it came from; both stay, as if kept. */
export function beside(t: Tabs, from: string | null, path: string): Tabs {
  const n = from ? keep(t, from) : t;
  if (n.open.includes(path)) return keep(n, path);
  const i = from ? n.open.indexOf(from) : -1;
  const at = i < 0 ? n.open.length : i + 1;
  return keep({ ...n, open: [...n.open.slice(0, at), path, ...n.open.slice(at)] }, path);
}
