import type { UpdateState } from "../types";

export const releaseNotes = (version: string) => `https://github.com/igorrius/rabbithole/releases/tag/${version}`;

export interface UpdateNotice {
  text: string;
  /** What the button does; null: there is nothing to press now. */
  action: "update" | "reload" | null;
  /** The release the notice is about, or "". */
  release: string;
  /** How much of the update is done, from 0 to 1; only while it is going on. */
  part?: number;
}

/** What to tell about a new release, or null; version is the one that has made this page. */
export function updateNotice(s: UpdateState | null, version: string): UpdateNotice | null {
  if (!s) return null;
  if (s.version !== version) return { text: `rabbithole ${s.version} is running`, action: "reload", release: s.version };
  if (s.stage === "installing") return { text: s.percent > 0 && s.percent < 100 ? `Downloading ${s.latest}: ${s.percent}%` : `Installing ${s.latest}…`, action: null, release: s.latest, part: s.percent / 100 };
  if (s.stage === "restarting") return { text: "Starting the new version…", action: null, release: s.latest, part: 1 };
  if (s.error) return { text: `Not updated: ${s.error}`, action: "update", release: s.latest };
  return s.latest ? { text: `rabbithole ${s.latest} is out`, action: "update", release: s.latest } : null;
}

/** What to say after the person has asked for a newer release, when the notice has nothing to say. */
export function checked(s: UpdateState, version: string): string {
  if (s.version !== version || s.stage !== "" || s.latest) return "";
  return `rabbithole ${version} is the latest version`;
}
