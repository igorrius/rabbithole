import { WidgetType } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import type { Implements } from "../types";

export interface IfaceMark {
  /** 0-based line of the document. */
  index: number;
  line: number;
  items: Implements[];
}

/** One mark for each type declaration that implements interfaces everyone knows. */
export function ifaceMarks(all: Implements[], doc: DiffDoc): IfaceMark[] {
  const index = new Map<number, number>();
  doc.lineMeta.forEach((m, i) => m.newNo > 0 && m.kind !== "hunk" && m.kind !== "gap" && index.set(m.newNo, i));
  const out = new Map<number, IfaceMark>();
  for (const x of all) {
    const i = index.get(x.line);
    if (i === undefined) continue;
    const known = out.get(x.line);
    if (known) known.items.push(x);
    else out.set(x.line, { index: i, line: x.line, items: [x] });
  }
  return [...out.values()];
}

/** The mark at the end of the line: "implements error · fmt.Stringer". */
export class IfaceMarkWidget extends WidgetType {
  constructor(readonly mark: IfaceMark) {
    super();
  }
  private text() {
    return this.mark.items.map((x) => x.interface).join(" · ");
  }
  eq(o: IfaceMarkWidget) {
    return o.mark.line === this.mark.line && o.text() === this.text();
  }
  toDOM() {
    const s = document.createElement("span");
    s.className = "cm-iface-mark";
    s.textContent = this.text();
    const { type } = this.mark.items[0];
    s.title = this.mark.items.map((x) => `${type} implements ${x.interface}:\n  ${x.methods.split("\n").join("\n  ")}`).join("\n\n");
    return s;
  }
}
