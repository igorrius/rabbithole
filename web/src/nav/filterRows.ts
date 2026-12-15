// The same keys in the Ukrainian and the US layout.
const UKRAINIAN = "йцукенгшщзхїфівапролджєячсмитьбю";
const LATIN = "qwertyuiop[]asdfghjkl;'zxcvbnm,.";

const toLatin = (s: string) => Array.from(s, (c) => LATIN[UKRAINIAN.indexOf(c)] ?? c).join("");

/** Indexes of the rows that contain every word of the query; those with all of it in the place come first. */
export function filterRows(rows: { text: string; place: string }[], query: string): number[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const inPlace: number[] = [];
  const inText: number[] = [];
  // Code is Latin, so a Cyrillic word is usually a forgotten layout switch.
  const has = (s: string, w: string) => s.includes(w) || s.includes(toLatin(w));
  rows.forEach((r, i) => {
    const place = r.place.toLowerCase();
    const all = `${place} ${r.text.toLowerCase()}`;
    if (words.every((w) => has(place, w))) inPlace.push(i);
    else if (words.every((w) => has(all, w))) inText.push(i);
  });
  return [...inPlace, ...inText];
}
