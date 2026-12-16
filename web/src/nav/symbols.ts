import type { CodeSymbol } from "../types";
import { libraryKind } from "./library";
import type { Frame } from "./nav";

/** "svc.Create" for package-level symbols, the bare name for handlers, fields and locals,
 *  and in languages that name code after its file: "ts:web/src/api.ts#load". */
export function symbolLabel(s: CodeSymbol): string {
  if (s.id.includes("#")) return s.name;
  if (s.kind === "handler" || s.kind === "field" || s.kind === "local" || s.kind === "package" || !s.pkg) return s.name;
  return `${s.pkg.split("/").pop()}.${s.name}`;
}

export function symbolFrame(s: CodeSymbol): Frame {
  return {
    path: s.loc.path, line: s.loc.line, col: s.loc.col, label: symbolLabel(s),
    range: { from: s.loc.startLine ?? s.loc.line, to: s.loc.endLine ?? s.loc.line },
  };
}

/** Where a symbol is declared, for people. */
export const symbolPlace = (s: CodeSymbol) => (s.loc.external ? (s.loc.path ? `${libraryKind(s.loc.path)} · ${s.pkg}` : s.pkg || "built in") : `${s.loc.path}:${s.loc.line}`);

/** Whether there is code to go to. */
export const canOpen = (s: CodeSymbol) => !s.loc.external || !!s.loc.path;

export const baseName = (path: string) => path.split("/").pop() ?? path;
