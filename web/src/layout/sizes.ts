/** Panel sizes the reviewer has changed; a missing one has its default. */
export interface Sizes {
  /** Sidebar width in pixels. */
  left?: number;
  /** Part of the sidebar height given to the routes, 0..1. */
  routes?: number;
}

export const DEFAULT_LEFT = 280;
const MIN_LEFT = 180;
const GUIDE = 320; // .ide-right
const MIN_CENTER = 320;
const MIN_ROUTES = 80;
const MIN_FILES = 120;

/** Sidebar width that keeps the sidebar and the editor usable. */
export function leftWidth(px: number, windowWidth: number): number {
  return Math.round(Math.max(MIN_LEFT, Math.min(px, windowWidth - GUIDE - MIN_CENTER)));
}

/** Share of the sidebar for the routes that leaves both lists visible. */
export function routesShare(px: number, sidebarHeight: number): number {
  return Math.max(MIN_ROUTES, Math.min(px, sidebarHeight - MIN_FILES)) / sidebarHeight;
}

// A cookie, not localStorage: every run listens on a new random port, and
// localStorage belongs to one port while cookies are shared by all of them.
const COOKIE = "rabbithole.layout";
const YEAR = 365 * 24 * 60 * 60;

export function sizesCookie({ left, routes }: Sizes): string {
  return `${COOKIE}=${left ?? ""}_${routes?.toFixed(4) ?? ""}; path=/; max-age=${YEAR}; samesite=strict`;
}

export function parseSizes(cookies: string): Sizes {
  const value = cookies
    .split("; ")
    .find((c) => c.startsWith(`${COOKIE}=`))
    ?.slice(COOKIE.length + 1);
  const [left, routes] = (value ?? "").split("_").map(Number);
  return { ...(left > 0 ? { left } : {}), ...(routes > 0 && routes < 1 ? { routes } : {}) };
}
