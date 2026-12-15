import type { Hint } from "../types";

export type Done = NonNullable<Hint["done"]> | "";

/** What became of the notes: clicks since the answer came win over what the server said in it. */
export const withClicks = (hints: Hint[], clicks: ReadonlyMap<string, Done>): Hint[] =>
  hints.map((h) => (clicks.has(h.id) ? { ...h, done: clicks.get(h.id) || undefined } : h));

export const toDo = (hints: Hint[]): Hint[] => hints.filter((h) => !h.done);

/** Those that can be brought back; the ones made into comments live on as comments. */
export const dismissed = (hints: Hint[]): Hint[] => hints.filter((h) => h.done === "dismissed");
