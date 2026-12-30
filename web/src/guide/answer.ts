import type { Answerer, GuideEvent, Hint } from "../types";

/** An answer on its way or finished. */
export interface Answer {
  state: "idle" | "running" | "done" | "error";
  text: string;
  /** Who is answering, while that is so. */
  by: Answerer | null;
  /** What the guide looks up right now. */
  tool: string | null;
  problem: string;
  detail: string;
  hints: Hint[];
  /** See GuideEvent. */
  outdated: string[];
  /** US dollars; 0: nothing, or unknown. */
  cost: number;
  /** With an error: the text and the hints are those of the answer that was there before. */
  earlier?: boolean;
}

export const idle: Answer = { state: "idle", text: "", by: null, tool: null, problem: "", detail: "", hints: [], outdated: [], cost: 0 };

export function apply(a: Answer, e: GuideEvent): Answer {
  switch (e.kind) {
    case "by":
      return { ...a, by: e.by ?? null };
    case "text":
      return { ...a, tool: null, text: a.text + (e.text ?? "") };
    case "tool":
      // What comes after a lookup is a new message.
      return { ...a, tool: e.tool ?? "", text: a.text.trim() ? a.text.trimEnd() + "\n\n" : "" };
    case "cost":
      return { ...a, cost: a.cost + (e.cost ?? 0) };
    case "done":
      return { ...idle, cost: a.cost, state: "done", text: e.text ?? "", hints: e.hints ?? [], outdated: e.outdated ?? [] };
    case "none":
      return idle;
    case "error":
      return { ...a, state: "error", tool: null, problem: e.problem ?? "failed", detail: e.text ?? "" };
  }
}

/** What to show for an answer that has failed: the one from before, if there is one, instead of half of a new one. */
export const failed = (a: Answer, before: Answer | null): Answer => (before ? { ...before, state: "error", problem: a.problem, detail: a.detail, cost: a.cost, earlier: true } : a);

/** "$0.0042" for a sum in US dollars, or "" when there is none. */
export function price(cost: number): string {
  if (cost <= 0) return "";
  if (cost < 0.0001) return "less than $0.0001";
  return `$${cost >= 0.1 ? cost.toFixed(2) : Number(cost.toPrecision(2)).toString()}`;
}

const LOOKUPS: Record<string, string> = {
  change: "Looking at the change…",
  symbol: "Looking at a declaration…",
  source: "Reading the code…",
  file: "Reading a file…",
  diff: "Reading the diff…",
  callers: "Looking for callers…",
  callees: "Looking at what it calls…",
  routes_to: "Looking for entry points…",
  find: "Looking for similar code…",
  module_facts: "Looking at the facts for a module…",
  module_test: "Trying the module on this code…",
  module_propose: "Preparing the draft…",
};

const CAUSES: Record<string, string> = { instruction: "an earlier review instruction", model: "another model", language: "another language", analysis: "no code analysis" };

/** Tells that a new answer may be worth asking for, or "". */
export function madeWith(outdated: string[]): string {
  const causes = outdated.map((o) => CAUSES[o]).filter(Boolean);
  return causes.length ? `Made with ${causes.join(" and ")}. The code is the same.` : "";
}

/** "Grok Build · grok-5", or "". */
export const byText = (by: Answerer | null): string => (by ? [by.provider, by.model].filter(Boolean).join(" · ") : "");

/** writing: a part of the answer is there already. */
export const lookingUp = (tool: string | null, writing = false) => (tool === null ? (writing ? "Writing…" : "Thinking…") : (LOOKUPS[tool] ?? "Reading the code…"));

/** Problems that stay until the settings change: there is no guide to ask. */
export const cannotAnswer = (problem: string) => ["not-set-up", "no-model", "not-installed"].includes(problem);

/** What to tell about a problem; settings: the panel with settings helps. */
export function advice(problem: string, detail: string): { text: string; command?: string; settings?: boolean } {
  switch (problem) {
    case "not-set-up":
      return { text: "The guide is not set up yet.", command: "rabbithole init", settings: true };
    case "no-model":
      return { text: "Choose a model for the guide.", settings: true };
    case "not-installed":
      return { text: `The guide cannot answer: ${detail}, then run:`, command: "rabbithole init" };
    case "signed-out":
      return { text: "The guide is signed out. Sign in again in a terminal:", command: "rabbithole init", settings: true };
    case "rate-limited":
      return { text: `The usage limit of your account is reached. ${detail}` };
    case "unknown-model":
      return { text: `This model is not available. ${detail}`, settings: true };
    case "no-tools":
      return { text: `This model cannot use tools, so it cannot read the code. Choose another one. ${detail}`, settings: true };
    case "stopped":
      return { text: "There is no answer yet." };
    default:
      return { text: `The guide could not answer: ${detail}` };
  }
}
