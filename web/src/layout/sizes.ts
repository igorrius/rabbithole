/** Panel sizes the reviewer has changed; a missing one has its default. */
export interface Sizes {
  /** Sidebar width in pixels. */
  left?: number;
  /** Part of the sidebar height given to the routes, 0..1. */
  routes?: number;
  /** Guide width in pixels. */
  right?: number;
  /** Height of the comments and report panel in pixels. */
  bottom?: number;
}

export const DEFAULTS = { left: 280, right: 320, bottom: 220 };
export const MIN_WIDTH = 180;
const HEADER = 32; // .ide-header
const MIN_CENTER = 320;
const MIN_EDITOR = 160;
const MIN_BOTTOM = 30; // its tabs
const MIN_ROUTES = 80;
const MIN_FILES = 120;

const within = (min: number, px: number, max: number) => Math.round(Math.max(min, Math.min(px, max)));

/** Width of a side panel that keeps it and the editor usable; other is the panel on the other side. */
export function panelWidth(px: number, windowWidth: number, other: number): number {
  return within(MIN_WIDTH, px, windowWidth - other - MIN_CENTER);
}

export function bottomHeight(px: number, windowHeight: number): number {
  return within(MIN_BOTTOM, px, windowHeight - HEADER - MIN_EDITOR);
}

/** Share of the sidebar for the routes that leaves both lists visible. */
export function routesShare(px: number, sidebarHeight: number): number {
  return Math.max(MIN_ROUTES, Math.min(px, sidebarHeight - MIN_FILES)) / sidebarHeight;
}

// A cookie, not localStorage: every run listens on a new random port, and
// localStorage belongs to one port while cookies are shared by all of them.
const COOKIE = "rabbithole.layout";
const YEAR = 365 * 24 * 60 * 60;
// Inside an editor the page is a frame of another site, where strict cookies are refused.
const SITE = typeof window !== "undefined" && window.parent !== window ? "samesite=none; secure" : "samesite=strict";

export function sizesCookie({ left, routes, right, bottom }: Sizes): string {
  const value = [left, routes?.toFixed(4), right, bottom].map((v) => v ?? "").join("_");
  return `${COOKIE}=${value}; path=/; max-age=${YEAR}; ${SITE}`;
}

export function parseSizes(cookies: string): Sizes {
  const value = cookies
    .split("; ")
    .find((c) => c.startsWith(`${COOKIE}=`))
    ?.slice(COOKIE.length + 1);
  const [left, routes, right, bottom] = (value ?? "").split("_").map(Number);
  return {
    ...(left > 0 ? { left } : {}),
    ...(routes > 0 && routes < 1 ? { routes } : {}),
    ...(right > 0 ? { right } : {}),
    ...(bottom > 0 ? { bottom } : {}),
  };
}

const COPY_COOKIE = "rabbithole.report";
export const DEFAULT_COPY = 340;

/** Width of the list to copy from in the report. */
export function copyWidth(px: number, total: number): number {
  return within(220, px, total - 260);
}

export function copyWidthCookie(px: number | undefined): string {
  return `${COPY_COOKIE}=${px ?? ""}; path=/; max-age=${YEAR}; ${SITE}`;
}

export function parseCopyWidth(cookies: string): number | undefined {
  const px = Number(
    cookies
      .split("; ")
      .find((c) => c.startsWith(`${COPY_COOKIE}=`))
      ?.slice(COPY_COOKIE.length + 1),
  );
  return px > 0 ? px : undefined;
}
