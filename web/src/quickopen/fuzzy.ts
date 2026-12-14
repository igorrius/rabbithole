/**
 * Subsequence fuzzy match. Higher is better; null when query chars don't all appear in order.
 * Bonuses: match inside the basename, consecutive characters, match at a word start.
 */
export function fuzzyScore(query: string, path: string): number | null {
  const q = query.toLowerCase();
  const p = path.toLowerCase();
  const baseStart = p.lastIndexOf("/") + 1;
  // Prefer matching entirely inside the basename; fall back to the whole path.
  return scoreFrom(q, p, baseStart, baseStart) ?? scoreFrom(q, p, 0, baseStart);
}

function scoreFrom(q: string, p: string, from: number, baseStart: number): number | null {
  let score = 0;
  let pi = from;
  let prev = -2;
  for (const ch of q) {
    const i = p.indexOf(ch, pi);
    if (i < 0) return null;
    score += 1;
    if (i >= baseStart) score += 2;
    if (i === prev + 1) score += 3;
    if (i === 0 || "/._-".includes(p[i - 1])) score += 2;
    prev = i;
    pi = i + 1;
  }
  return score - p.length * 0.01; // shorter paths win ties
}

/** Paths matching query, best first. Empty query keeps the original order. */
export function rank(query: string, paths: string[]): string[] {
  if (!query) return paths;
  return paths
    .map((p) => ({ p, s: fuzzyScore(query, p) }))
    .filter((x): x is { p: string; s: number } => x.s !== null)
    .sort((a, b) => b.s - a.s)
    .map((x) => x.p);
}
