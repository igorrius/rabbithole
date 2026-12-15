export interface Span {
  from: number;
  to: number;
}

/** Every identifier of a text, keywords included. */
export function identifiers(text: string): Span[] {
  const out: Span[] = [];
  for (const m of text.matchAll(/[\p{L}_][\p{L}\p{Nd}_]*|\p{Nd}[\p{L}\p{Nd}_]*/gu)) {
    if (!/^\p{Nd}/u.test(m[0])) out.push({ from: m.index, to: m.index + m[0].length });
  }
  return out;
}

/** The identifier that contains or touches the given offset of a line. */
export function identifierAt(text: string, offset: number): Span | null {
  return identifiers(text).find((r) => r.from <= offset && offset <= r.to) ?? null;
}

/** The "app" of "app.Service", given where "Service" starts; only when nothing comes before it. */
export function qualifierOf(text: string, from: number): Span | null {
  if (text[from - 1] !== ".") return null;
  const q = identifiers(text).find((r) => r.to === from - 1);
  return q && text[q.from - 1] !== "." ? q : null;
}
