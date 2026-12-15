// The same keys in the Ukrainian and the US layout.
const UKRAINIAN = "йцукенгшщзхїфівапролджєячсмитьбю";
const LATIN = "qwertyuiop[]asdfghjkl;'zxcvbnm,.";

const toLatin = (s: string) => Array.from(s, (c) => LATIN[UKRAINIAN.indexOf(c)] ?? c).join("");

/** The words of a query, lower-case. */
export const wordsOf = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);

/** Whether a lower-case text contains a word. Code is Latin, so a Cyrillic word is usually a forgotten layout switch. */
export const hasWord = (text: string, word: string) => text.includes(word) || text.includes(toLatin(word));

/** Indexes of the rows that contain every word of the query; those with all of it in the place come first. */
export function filterRows(rows: { text: string; place: string; find?: string }[], query: string): number[] {
  const words = wordsOf(query);
  const inPlace: number[] = [];
  const inText: number[] = [];
  rows.forEach((r, i) => {
    const place = r.place.toLowerCase();
    const all = `${place} ${r.text.toLowerCase()} ${r.find?.toLowerCase() ?? ""}`;
    if (words.every((w) => hasWord(place, w))) inPlace.push(i);
    else if (words.every((w) => hasWord(all, w))) inText.push(i);
  });
  return [...inPlace, ...inText];
}
