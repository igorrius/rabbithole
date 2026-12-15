/** The identifier that contains or touches the given offset of a line. */
export function identifierAt(text: string, offset: number): { from: number; to: number } | null {
  for (const m of text.matchAll(/[\p{L}_][\p{L}\p{Nd}_]*|\p{Nd}[\p{L}\p{Nd}_]*/gu)) {
    const to = m.index + m[0].length;
    if (offset < m.index) return null;
    if (offset <= to && !/^\p{Nd}/u.test(m[0])) return { from: m.index, to };
  }
  return null;
}
