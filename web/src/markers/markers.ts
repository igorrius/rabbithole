import { isBroken, withoutProgram } from "../nav/analysisText";
import { structureOnly } from "../routes/routeState";
import type { Analysis, Hint, Marker, MarkerKind } from "../types";

export interface Markers {
  kinds: MarkerKind[];
  markers: Marker[];
}

export const noMarkers: Markers = { kinds: [], markers: [] };

/** What is left to look at: kinds that are on, and nothing the reviewer has dealt with. */
export function toLookAt({ kinds, markers }: Markers): Marker[] {
  const on = new Set(kinds.filter((k) => k.on).map((k) => k.id));
  return markers.filter((m) => on.has(m.kind) && !m.done);
}

/** Those that can be brought back. */
export const dismissedMarkers = ({ markers }: Markers): Marker[] => markers.filter((m) => m.done === "dismissed");

/** How many of every kind are left, also of kinds that are off. */
export function countByKind({ markers }: Markers): Map<string, number> {
  const out = new Map<string, number>();
  for (const m of markers) if (!m.done) out.set(m.kind, (out.get(m.kind) ?? 0) + 1);
  return out;
}

export function countByPath(markers: Marker[]): Map<string, number> {
  const out = new Map<string, number>();
  for (const m of markers) out.set(m.path, (out.get(m.path) ?? 0) + 1);
  return out;
}

/** What the rules could not look at, or "". */
export function notChecked({ mode, problems, languages }: Pick<Analysis, "mode" | "problems" | "languages">): string {
  const why = problems[0] ? ` ${problems[0].package}: ${problems[0].message}` : "";
  const what = isBroken({ mode, problems }) ? "Some of the code does not compile on this computer" : "Some calls could not be followed";
  if (mode === "partial") return `${what}, so dead code, missing tests and neighbors were not looked at, and the other rules may have missed something.${why}`;
  if (mode === "ast") return `The code could not be type-checked on this computer, so most rules had nothing to work with.${why}`;
  const names = structureOnly(languages);
  if (!names) return "";
  return withoutProgram(problems) ? `Calls of ${names} are not known without a language server, so Contract, Neighbors and Input were not looked at.` : `The rules about code do not know ${names} yet.`;
}

export const withDone = (all: Markers, id: string, done: Marker["done"]): Markers => ({ ...all, markers: all.markers.map((m) => (m.id === id ? { ...m, done } : m)) });

/** The IDs to turn off after a click on one kind. */
export const offAfter = (kinds: MarkerKind[], clicked: string): string[] => kinds.filter((k) => (k.id === clicked ? k.on : !k.on)).map((k) => k.id);

/** The server remembers what became of a marker in the same way as for notes of the guide. */
export const asHint = (m: Marker): Hint => ({ id: m.id, path: m.path, line: m.line, hunkId: m.hunkId, kind: "marker", text: m.text });

export const kindName = (kinds: MarkerKind[], id: string): string => kinds.find((k) => k.id === id)?.name ?? id;

/** What the places of a marker are. */
export const placesAre = (m: Marker): string => ({ neighbors: "as in", input: "its way:" }[m.kind] ?? "still used as before in");

export function placesCount({ kind, total }: Marker): string {
  if (kind === "neighbors") return `${total} to compare with`;
  if (kind === "input") return `${total} ${total === 1 ? "step" : "steps"} on its way`;
  return `${total === 1 ? "1 place uses" : `${total} places use`} it as before`;
}

/** What the guide is asked about a marker: the rules only suspect, the guide can read the code. */
export function questionAbout(m: Marker): string {
  const places = m.places.map((p) => `${p.site.path}:${p.site.line}`);
  const used = places.length ? `\n${{ neighbors: "The others call it at", input: "Its way from the request to the database" }[m.kind] ?? "Used at"}: ${places.join(", ")}${m.total > places.length ? ` and ${m.total - places.length} more places` : ""}.` : "";
  return `${m.text}${/[.!?]$/.test(m.text) ? "" : "."}${used}\n\nIs this a real problem here, and what would you do about it?`;
}
