import { isLibrary } from "./library";
import type { Side } from "../types";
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
  /** Changed functions the reviewer has been to. The server leaves out those that have changed since. */
  opened?: (Opened | string)[];
  /** Where the cursor was in the files of the other tabs. */
  spots?: Spot[];
  /** Comments and replies that are not finished; see comments/drafts.ts. */
  drafts?: unknown;
  /** Questions to the guide that are not sent; see guide/unsent.ts. */
  unsent?: unknown;
  /** Changed files that are shown whole instead of as a diff. */
  whole?: string[];
  /** The overview of the guide is collapsed. */
  overviewClosed?: boolean;
}

/** A function and its lines in the commit of the place. Up to v0.95.2 only its ID was kept. */
export interface Opened {
  id: string;
  path: string;
  from: number;
  to: number;
}

/** A line of a file, with a 1-based byte column. */
export interface Spot {
  path: string;
  side: Side;
  line: number;
  col: number;
}

const strings = (x: unknown): x is string[] => Array.isArray(x) && x.every((s) => typeof s === "string");
const frames = (x: unknown): x is Frame[] => Array.isArray(x) && x.every((f) => typeof f?.path === "string" && typeof f.line === "number" && typeof f.label === "string");

/** Whether a place was saved for this commit. */
export const isFor = (saved: unknown, head: string) => (saved as Place | null)?.head === head;

/**
 * Checks a saved place and fits it to the review as it is now. files are those that can be opened,
 * changed or not; the server has brought lines and names to this commit already.
 */
export function restorePlace(saved: unknown, head: string, files: string[]): Place | null {
  const p = saved as Place | null;
  if (p?.v !== 1 || !strings(p.tabs) || !strings(p.blocks) || !frames(p.stack) || !frames(p.future)) return null;
  if (isFor(p, head)) return { ...p, stack: unrolled(p.stack) };
  const known = new Set(files);
  const there = (path: string) => known.has(path) || isLibrary(path);
  const tabs = p.tabs.filter(there);
  const stack = unrolled(p.stack.filter((f) => there(f.path)));
  const tab = tabs[tabs.length - 1];
  return { ...p, opened: (p.opened ?? []).filter((o) => typeof o !== "string"), tabs, stack: stack.length || !tab ? stack : [{ path: tab, line: 0, label: tab.split("/").pop()! }], future: p.future.filter((f) => there(f.path)) };
}
