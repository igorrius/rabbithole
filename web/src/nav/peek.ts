const WHOLE = 18; // shorter code is shown whole
const START = 15; // of longer code this many lines
const COMMENT = 8;

/** What fits into a popup: the doc comment, shortened, and the beginning of the code. */
export function peek(text: string): { text: string; more: number } {
  const lines = text.split("\n");
  const found = lines.findIndex((l) => !l.startsWith("//"));
  const start = found < 0 ? lines.length : found;
  const comment = start > COMMENT + 2 ? [...lines.slice(0, COMMENT), "// …"] : lines.slice(0, start);
  const code = lines.slice(start);
  const shown = code.length > WHOLE ? code.slice(0, START) : code;
  return { text: [...comment, ...shown].join("\n"), more: code.length - shown.length };
}
