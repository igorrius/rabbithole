import { goLanguage } from "@codemirror/lang-go";
import { highlightCode } from "@lezer/highlight";
import { ideHighlight } from "../diff/highlight";
import { identifiers, qualifierOf } from "../diff/identifier";
import { byteCol } from "../nav/columns";

export interface Piece {
  text: string;
  className?: string;
  /** Set on identifiers. */
  word?: { line: number; col: number; qualifier?: number };
}

/** Splits Go source into colored pieces where every identifier knows its place in the file. */
export function pieces(text: string, firstLine: number): Piece[] {
  const lines = text.split("\n");
  const out: Piece[] = [];
  let row = 0;
  let at = 0;
  highlightCode(
    text,
    goLanguage.parser.parse(text),
    ideHighlight,
    (code, classes) => {
      const className = classes || undefined;
      let done = 0;
      for (const { from, to } of identifiers(code)) {
        if (from > done) out.push({ text: code.slice(done, from), className });
        const q = qualifierOf(lines[row], at + from);
        out.push({
          text: code.slice(from, to),
          className,
          word: { line: firstLine + row, col: byteCol(lines[row], at + from), ...(q ? { qualifier: byteCol(lines[row], q.from) } : {}) },
        });
        done = to;
      }
      if (done < code.length) out.push({ text: code.slice(done), className });
      at += code.length;
    },
    () => {
      out.push({ text: "\n" });
      row++;
      at = 0;
    },
  );
  return out;
}
