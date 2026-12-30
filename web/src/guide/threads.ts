// Conversations with the guide: each explanation and each question has its own.
import { symbolLabel } from "../nav/symbols";
import type { CodeSymbol, GuideMessage, GuideQuestion, LeftOut } from "../types";

export interface Thread {
  v: 1;
  id: string;
  kind: "explain" | "question" | "module" | "rule";
  title: string;
  /** The commit it was started for. */
  head: string;
  /** What it is about. */
  symbol?: string;
  path?: string;
  line?: number;
  trail?: string[];
  /** The piece of code it is about, at path and line. */
  fragment?: { text: string; symbol?: string };
  /** The entry point module or the rule it changes. */
  module?: string;
  messages: GuideMessage[];
  /** What the guide did not get when it was asked last. */
  leftOut?: LeftOut;
  /** Read ones are in the archive. */
  read: boolean;
  /** Collapsed to its title. */
  closed: boolean;
  updatedAt: number;
}

interface Start {
  id: string;
  head: string;
  now: number;
}

export function explained({ id, head, now, symbol }: Start & { symbol: CodeSymbol }): Thread {
  return {
    v: 1, id, head, kind: "explain", title: symbolLabel(symbol), symbol: symbol.id, path: symbol.loc.path, line: symbol.loc.line,
    messages: [], read: false, closed: false, updatedAt: now,
  };
}

export function question({ id, head, now, text, symbol, trail, place, fragment }: Start & { text: string; fragment?: Thread["fragment"]; symbol: CodeSymbol | null; trail: string[]; place: { path: string; line: number } | null }): Thread {
  return {
    v: 1, id, head, kind: "question", title: text.split("\n")[0], symbol: symbol?.id, path: place?.path, line: place?.line, trail, ...(fragment ? { fragment } : {}),
    messages: [{ role: "user", text }], read: false, closed: false, updatedAt: now,
  };
}

/** Threads in which the guide writes a program. */
export const writes = (t: Thread) => t.kind === "module" || t.kind === "rule";

/** A conversation in which the guide writes an entry point module or a rule. */
export function moduleThread({ id, head, now, text, title, module, kind = "module" }: Start & { text: string; title: string; module?: string; kind?: "module" | "rule" }): Thread {
  return { v: 1, id, head, kind, title, ...(module ? { module } : {}), messages: [{ role: "user", text }], read: false, closed: false, updatedAt: now };
}

export const asked = (t: Thread, text: string, now: number): Thread => ({ ...t, messages: [...t.messages, { role: "user", text }], read: false, closed: false, updatedAt: now });
export const answered = (t: Thread, text: string, now: number, cost = 0): Thread => ({ ...t, messages: [...t.messages, { role: "guide", text, ...(cost > 0 ? { cost } : {}) }], updatedAt: now });

/** What to tell when the guide does not get the whole conversation, or "". */
export function forgotten({ leftOut }: Thread): string {
  if (!leftOut?.count) return "";
  const { after, count } = leftOut;
  const which = after > 0 ? `${count === 1 ? "the message" : `the ${count} messages`} after the first one` : count === 1 ? "the first message" : `the first ${count} messages`;
  return `This conversation is long: the guide no longer sees ${which}. Repeat what matters in your question.`;
}

/** Whether the guide has the next word. */
export const pending = (t: Thread) => t.messages[t.messages.length - 1]?.role !== "guide";

/** An explanation alone, which can be made anew. */
export const refreshable = (t: Thread) => t.kind === "explain" && t.messages.length === 1;

/** The thread as it is asked about again: without any answer it is about the commit of now. */
export const askedAgain = (t: Thread, head: string): Thread => (t.messages.some((m) => m.role === "guide") ? t : { ...t, head });

/** What to ask the guide to get the next answer. */
export function questionOf(t: Thread): GuideQuestion {
  if (t.kind === "module" || t.kind === "rule") return { kind: t.kind, module: t.module, messages: t.messages };
  if (t.messages.length === 0) return { kind: "explain", symbol: t.symbol };
  return { kind: "chat", symbol: t.symbol, trail: t.trail, path: t.path, line: t.line, ...(t.fragment ? { fragment: t.fragment } : {}), messages: t.messages };
}

export const sorted = (all: Thread[]) => [...all].sort((a, b) => b.updatedAt - a.updatedAt);

export function splitThreads(all: Thread[]): { open: Thread[]; archive: Thread[] } {
  const s = sorted(all);
  return { open: s.filter((t) => !t.read), archive: s.filter((t) => t.read) };
}

export function restoreThreads(saved: unknown): Thread[] {
  if (!Array.isArray(saved)) return [];
  return saved.filter(
    (t): t is Thread =>
      t?.v === 1 && typeof t.id === "string" && typeof t.title === "string" && typeof t.updatedAt === "number" && Array.isArray(t.messages) &&
      t.messages.every((m: GuideMessage) => typeof m?.text === "string" && (m.role === "user" || m.role === "guide")),
  );
}

/** "guardrail.accessControl" of a full symbol ID. */
const shortSymbol = (id: string) => (id.split("/").pop() ?? id).replace(/[()*]/g, "");

/** What a folded thread was about: the code, and how the first answer begins. Titles such as "Why?" say neither. */
export function threadGist(t: Thread): { code: string; answer: string } {
  const [first = "", ...rest] = (t.fragment?.text ?? "").trim().split("\n");
  const code = first ? first.trim() + (rest.length ? " …" : "") : t.kind === "question" && t.symbol ? shortSymbol(t.symbol) : "";
  return { code, answer: firstLine(t.messages.find((m) => m.role === "guide")?.text ?? "") };
}

/** The first line of prose in Markdown, as plain text; a heading only if there is nothing else. */
function firstLine(markdown: string): string {
  const lines = markdown
    .replace(/^```[\s\S]*?^```$/gm, "")
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
  const line = lines.find((l) => !l.startsWith("#")) ?? lines[0] ?? "";
  return line
    .replace(/^(#+|[-*+]|\d+[.)]|>)\s+/, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\*\*|__|`/g, "")
    .trim();
}
