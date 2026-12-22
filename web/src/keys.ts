// The only list of shortcuts: both the handler and the cheat sheet read it.

export type CommandId = "deeper" | "definition" | "usages" | "implementations" | "next" | "previous" | "back" | "forward" | "files" | "routes" | "comment" | "reviewed" | "fileReviewed" | "explain" | "ask" | "wider" | "narrower" | "flow" | "only" | "whole" | "locate" | "editor" | "help";

/** Two quick taps. Not a combination: keymap.ts watches for it, commandFor never finds it. */
export const DOUBLE_SHIFT = "Shift Shift";

export interface Command {
  id: CommandId;
  label: string;
  group: "Navigate" | "Review" | "Guide";
  /** The main key first. Mod is Ctrl or Cmd. */
  keys: string[];
  /** Works only inside an editor, see editor/bridge.ts. */
  inEditor?: boolean;
}

export const COMMANDS: Command[] = [
  { id: "deeper", label: "Next changed function: deeper from here, or what is left", group: "Navigate", keys: ["G"] },
  { id: "definition", label: "Go to definition", group: "Navigate", keys: ["D", "Mod+B", "F12"] },
  { id: "usages", label: "Find usages", group: "Navigate", keys: ["U", "Shift+F12"] },
  { id: "implementations", label: "Go to implementations of an interface or its method", group: "Navigate", keys: ["I", "Mod+Alt+B"] },
  { id: "back", label: "Back, one level up", group: "Navigate", keys: ["Alt+ArrowLeft"] },
  { id: "forward", label: "Forward again", group: "Navigate", keys: ["Alt+ArrowRight"] },
  { id: "flow", label: "Show the code at the cursor in Flow, and back", group: "Navigate", keys: ["F"] },
  { id: "only", label: "Hold: only the lines with the highlighted name", group: "Navigate", keys: ["H"] },
  { id: "files", label: "Go to a file, function or type, also by a pasted path:line or link", group: "Navigate", keys: ["Mod+P", DOUBLE_SHIFT] },
  { id: "locate", label: "Show the file among all files of the project", group: "Navigate", keys: ["L"] },
  { id: "editor", label: "Open the line in the editor", group: "Navigate", keys: ["O", "F4"], inEditor: true },
  { id: "routes", label: "Find a route", group: "Navigate", keys: ["S"] },
  { id: "next", label: "Next change", group: "Review", keys: ["N", "F7"] },
  { id: "previous", label: "Previous change", group: "Review", keys: ["P", "Shift+F7"] },
  { id: "whole", label: "Whole file as it is now, without deleted lines, and back", group: "Review", keys: ["W"] },
  { id: "comment", label: "Comment on the line", group: "Review", keys: ["C"] },
  { id: "reviewed", label: "Mark the change reviewed", group: "Review", keys: ["R"] },
  { id: "fileReviewed", label: "Mark the file reviewed, open the next", group: "Review", keys: ["Shift+R"] },
  { id: "explain", label: "Explain the code at the cursor", group: "Guide", keys: ["E"] },
  { id: "ask", label: "Ask the guide about the code at the cursor", group: "Guide", keys: ["A"] },
  { id: "wider", label: "Highlight more code around", group: "Guide", keys: ["Alt+ArrowUp"] },
  { id: "narrower", label: "Highlight less code", group: "Guide", keys: ["Alt+ArrowDown"] },
  { id: "help", label: "Show these keys", group: "Review", keys: ["?", "F1"] },
];

export type KeyPress = Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">;

/** The Latin letter of a key, also on other alphabets; otherwise the key itself. */
function nameOf(e: KeyPress): string {
  if (/^Key[A-Z]$/.test(e.code) && e.key.length === 1 && e.key.charCodeAt(0) > 127) return e.code.slice(3);
  return e.key.length === 1 ? e.key.toUpperCase() : e.key;
}

/** plain: an ordinary character, which a text field needs for itself. */
export function commandFor(e: KeyPress): { id: CommandId; plain: boolean } | null {
  const name = nameOf(e);
  const mod = e.ctrlKey || e.metaKey;
  for (const c of COMMANDS) {
    for (const k of c.keys) {
      const parts = k.split("+");
      const key = parts.pop();
      if (key !== name) continue;
      const [needMod, needAlt, needShift] = ["Mod", "Alt", "Shift"].map((m) => parts.includes(m));
      if (needMod && !mod) continue;
      // Alt+arrows also work with Ctrl held; "?" needs Shift on most layouts.
      if (needAlt !== e.altKey || (!needAlt && needMod !== mod) || (key !== "?" && needShift !== e.shiftKey)) continue;
      return { id: c.id, plain: !needMod && !needAlt && key.length === 1 };
    }
  }
  return null;
}

/** Whether the event is about the main key of a command, whatever else is pressed by now. */
export function holds(id: CommandId, e: KeyPress): boolean {
  return COMMANDS.find((c) => c.id === id)!.keys.some((k) => k.split("+").pop() === nameOf(e));
}

export const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);

const SYMBOLS: Record<string, string> = { ArrowLeft: "←", ArrowRight: "→", ArrowUp: "↑", ArrowDown: "↓" };

export function keyLabel(key: string, mac = isMac): string {
  const names: Record<string, string> = mac ? { Mod: "⌘", Alt: "⌥", Shift: "⇧" } : { Mod: "Ctrl" };
  const combination = (k: string) =>
    k
      .split("+")
      .map((p) => names[p] ?? SYMBOLS[p] ?? p)
      .join(mac ? "" : "+");
  return key.split(" ").map(combination).join(" ");
}

/** All keys of a command, for tooltips. */
export const keysOf = (id: CommandId) => COMMANDS.find((c) => c.id === id)!.keys.map((k) => keyLabel(k)).join(" or ");
