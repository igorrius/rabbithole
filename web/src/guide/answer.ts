import type { GuideEvent, Hint } from "../types";

/** An answer on its way or finished. */
export interface Answer {
  state: "idle" | "running" | "done" | "error";
  text: string;
  /** What the guide looks up right now. */
  tool: string | null;
  problem: string;
  detail: string;
  hints: Hint[];
  /** See GuideEvent. */
  outdated: string[];
}

export const idle: Answer = { state: "idle", text: "", tool: null, problem: "", detail: "", hints: [], outdated: [] };

export function apply(a: Answer, e: GuideEvent): Answer {
  switch (e.kind) {
    case "text":
      return { ...a, tool: null, text: a.text + (e.text ?? "") };
    case "tool":
      return { ...a, tool: e.tool ?? "" };
    case "done":
      return { ...idle, state: "done", text: e.text ?? "", hints: e.hints ?? [], outdated: e.outdated ?? [] };
    case "none":
      return idle;
    case "error":
      return { ...a, state: "error", tool: null, problem: e.problem ?? "failed", detail: e.text ?? "" };
  }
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

export const lookingUp = (tool: string | null) => (tool === null ? "Thinking…" : (LOOKUPS[tool] ?? "Reading the code…"));

/** What to tell about a problem; settings: the panel with settings helps. */
export function advice(problem: string, detail: string): { text: string; command?: string; settings?: boolean } {
  switch (problem) {
    case "not-set-up":
      return { text: "The guide is not set up yet.", command: "rabbithole init", settings: true };
    case "no-model":
      return { text: "Choose a model for the guide.", settings: true };
    case "not-installed":
      return { text: "Claude Code is not installed. Get it from code.claude.com, then run:", command: "rabbithole init" };
    case "signed-out":
      return { text: "The guide is signed out. Sign in again in a terminal:", command: "rabbithole init" };
    case "rate-limited":
      return { text: `The usage limit of your subscription is reached. ${detail}` };
    case "unknown-model":
      return { text: `This model is not available. ${detail}`, settings: true };
    case "stopped":
      return { text: "There is no answer yet." };
    default:
      return { text: `The guide could not answer: ${detail}` };
  }
}
