import { unrolled, type Frame } from "./nav";

/** Where the reviewer stopped. Kept by the server, so it survives a restart. */
export interface Place {
  v: 1;
  /** The commit it was saved for. */
  head: string;
  tabs: string[];
  /** See files/tabs.ts. */
  usedTabs?: string[];
  keptTabs?: string[];
  stack: Frame[];
  future: Frame[];
  /** Keys of opened context blocks. */
  blocks: string[];
  bottom: "start" | "behavior" | "input" | "comments" | "markers" | "report" | "flow";
  /** Which files the sidebar lists. */
  filesMode?: "changed" | "all";
  /** IDs of dismissed hints, up to v0.30; the server remembers them now. */
  dismissed?: string[];
  /** IDs of changed functions the reviewer has been to, in this commit. */
  opened?: string[];
  /** Changed files that are shown whole instead of as a diff. */
  whole?: string[];
  /** The overview of the guide is collapsed. */
  overviewClosed?: boolean;
}

const strings = (x: unknown): x is string[] => Array.isArray(x) && x.every((s) => typeof s === "string");
const frames = (x: unknown): x is Frame[] => Array.isArray(x) && x.every((f) => typeof f?.path === "string" && typeof f.line === "number" && typeof f.label === "string");

/** Checks a saved place and fits it to the review as it is now; files are the paths it contains. */
export function restorePlace(saved: unknown, head: string, files: string[]): Place | null {
  const p = saved as Place | null;
  if (p?.v !== 1 || !strings(p.tabs) || !strings(p.blocks) || !frames(p.stack) || !frames(p.future)) return null;
  if (p.head === head) return { ...p, stack: unrolled(p.stack) };
  // Other code: files outside the review may be gone, and the path of the dive may lead nowhere.
  const known = new Set(files);
  const tabs = p.tabs.filter((t) => known.has(t));
  const last = p.stack.filter((f) => known.has(f.path)).slice(-1);
  const tab = tabs[tabs.length - 1];
  return { ...p, opened: [], tabs, stack: last.length || !tab ? last : [{ path: tab, line: 0, label: tab.split("/").pop()! }], future: [] };
}
