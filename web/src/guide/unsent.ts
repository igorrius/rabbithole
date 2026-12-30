import { useSyncExternalStore } from "react";

/**
 * Questions that are typed but not sent. A field is gone while its thread is folded, and with
 * the page, so the text lives here, by the thread it belongs to, and is saved with the place.
 */
const texts = new Map<string, string>();
const listeners = new Set<() => void>();

/** Tells about every change; returns how to stop. */
export function onUnsent(l: () => void) {
  listeners.add(l);
  return () => void listeners.delete(l);
}

/** The field for a new question; the others have the ID of their thread. */
export const NEW = "new";

export function setUnsent(key: string, text: string) {
  if ((texts.get(key) ?? "") === text) return;
  if (text) texts.set(key, text);
  else texts.delete(key);
  listeners.forEach((l) => l());
}

export const unsentText = (key: string) => texts.get(key) ?? "";

/** What to save. */
export const unsent = (): Record<string, string> => Object.fromEntries([...texts].filter(([, t]) => t.trim()));

/** Brings back what was saved; what is written here already wins. */
export function restoreUnsent(saved: unknown) {
  if (typeof saved !== "object" || saved === null) return;
  for (const [key, text] of Object.entries(saved)) if (typeof text === "string" && !texts.has(key)) setUnsent(key, text);
}

export const useUnsent = (key: string) => useSyncExternalStore(onUnsent, () => unsentText(key));
