import { WidgetType } from "@codemirror/view";
import type { DiffDoc } from "../diff/diffDoc";
import { keysOf } from "../keys";
import { symbolLabel } from "../nav/symbols";
import type { ImplementedMark } from "../types";

/** The marks of the lines on the screen, one for each: an interface written on one line
 *  speaks for its methods. index is the 0-based line of the document. */
export function implMarks(all: ImplementedMark[], doc: DiffDoc): { index: number; mark: ImplementedMark }[] {
  const index = new Map<number, number>();
  doc.lineMeta.forEach((m, i) => m.newNo > 0 && m.kind !== "hunk" && m.kind !== "gap" && index.set(m.newNo, i));
  return all.flatMap((mark, n) => {
    const { line } = mark.symbol.loc;
    const i = index.get(line);
    return i === undefined || all[n - 1]?.symbol.loc.line === line ? [] : [{ index: i, mark }];
  });
}

/** "implemented by memory.Store" for the only one, "3 implementations" for several. */
export function implText({ first, total, tests }: ImplementedMark): string {
  return `${total === 1 ? `implemented by ${symbolLabel(first)}` : `${total} implementations`}${tests ? ", in tests" : ""}`;
}

/** The mark at the end of the line of an interface or of a method of one. A click leads there. */
export class ImplMarkWidget extends WidgetType {
  constructor(
    readonly mark: ImplementedMark,
    readonly onOpen: (at: { x: number; y: number }) => void,
  ) {
    super();
  }
  eq(o: ImplMarkWidget) {
    return o.mark.symbol.id === this.mark.symbol.id && implText(o.mark) === implText(this.mark);
  }
  toDOM() {
    const b = document.createElement("button");
    b.className = "cm-impl-mark";
    b.tabIndex = -1;
    b.textContent = implText(this.mark);
    b.title = `${this.mark.total === 1 ? "Go to it" : "Choose one to go to"} (${keysOf("implementations")})`;
    b.onclick = () => {
      const r = b.getBoundingClientRect();
      this.onOpen({ x: r.left, y: r.bottom });
    };
    return b;
  }
  ignoreEvent() {
    return true;
  }
}
