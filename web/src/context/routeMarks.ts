import { WidgetType } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import type { EntryMark } from "../types";

export interface RouteMark {
  /** 0-based line of the document. */
  index: number;
  line: number;
  tag: string;
  text: string;
  entries: EntryMark[];
}

/** What to write at the lines that register routes, and at the functions that serve them. */
export function routeMarks(entries: EntryMark[], doc: DiffDoc): RouteMark[] {
  const rows = doc.text.split("\n");
  const index = new Map<number, number>();
  doc.lineMeta.forEach((m, i) => m.newNo > 0 && m.kind !== "hunk" && m.kind !== "gap" && index.set(m.newNo, i));
  const out = new Map<string, RouteMark>();
  for (const e of entries) {
    const i = index.get(e.line);
    if (i === undefined) continue;
    const key = `${e.line} ${e.tag}`;
    const known = out.get(key);
    if (known) {
      known.entries.push(e);
      known.text = `${known.entries.length} routes`;
      continue;
    }
    const said = e.at === "site" && e.label.split(" ").every((w) => rows[i].includes(w));
    out.set(key, { index: i, line: e.line, tag: e.tag, text: said ? "route" : e.label, entries: [e] });
  }
  return [...out.values()];
}

/** The mark itself, at the end of the line. */
export class RouteMarkWidget extends WidgetType {
  constructor(readonly mark: RouteMark, readonly onOpen: (e: EntryMark) => void) {
    super();
  }
  eq(o: RouteMarkWidget) {
    return o.mark.line === this.mark.line && o.mark.tag === this.mark.tag && o.mark.text === this.mark.text;
  }
  toDOM() {
    const { tag, text, entries } = this.mark;
    const b = document.createElement("button");
    b.className = "cm-route-mark";
    b.tabIndex = -1;
    const t = document.createElement("span");
    t.className = "cm-route-tag";
    t.textContent = tag;
    b.append(t, text);
    b.title = `${entries.map((e) => e.label).join("\n")}\n${entries[0].at === "site" ? "An entry point is registered here" : "Runs for this entry point"}. Click to see it in Routes.`;
    b.onclick = () => this.onOpen(entries[0]);
    return b;
  }
  ignoreEvent() {
    return true;
  }
}
