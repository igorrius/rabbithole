/** Drawings in one line, in the colour of the text around them. */
const DRAWINGS: Record<string, string> = {
  // a shield
  security: "M8 1.6l5.2 1.9v3.9c0 3.3-2.2 5.7-5.2 7-3-1.3-5.2-3.7-5.2-7V3.5z M5.7 7.9l1.7 1.7 3-3.2",
  // two arrows side by side, in opposite directions
  concurrency: "M1.8 5.3h12 M10.8 2.3l3 3-3 3 M14.2 10.7h-12 M5.2 7.7l-3 3 3 3",
  // a warning sign
  failures: "M8 2.1l6.3 11.3H1.7z M8 6.3v3.4 M8 11.6v.1",
  // a speedometer
  performance: "M2.9 12.8a6.4 6.4 0 1 1 10.2 0 M8 9.2l2.9-3.5 M3.6 8.9h.9 M8 4.6v.8 M11.5 8.9h.9",
  // a test tube
  tests: "M5.2 1.8h5.6 M6.1 1.8v10.1a1.9 1.9 0 0 0 3.8 0V1.8 M6.1 8h3.8",
};
// a magnifying glass, for those of the user
const OWN = "M6.9 2.2a4.7 4.7 0 1 1 0 9.4 4.7 4.7 0 0 1 0-9.4z M10.4 10.4l3.6 3.6";

export function LookIcon({ id }: { id: string }) {
  return (
    <svg className="look-icon" viewBox="0 0 16 16" width="15" height="15" aria-hidden fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round">
      <path d={DRAWINGS[id] ?? OWN} />
    </svg>
  );
}
