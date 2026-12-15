import { useEffect, useRef } from "react";
import { commandFor, type CommandId } from "./keys";

const typing = (t: EventTarget | null) => t instanceof HTMLElement && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT");

/**
 * Runs the shortcuts of keys.ts wherever the focus is. Our key combinations
 * never reach the browser, so F12 does not open its tools and Alt+← does not
 * leave the review, even when there is nothing to do.
 */
export function useGlobalKeys(run: (id: CommandId) => void, onEscape: () => void, blocked: boolean) {
  const live = useRef({ run, onEscape, blocked });
  live.current = { run, onEscape, blocked };
  useEffect(() => {
    // First in line, before the editor and the popups.
    const onKey = (e: KeyboardEvent) => {
      const c = commandFor(e);
      if (!c || (c.plain && (typing(e.target) || live.current.blocked))) return;
      e.preventDefault();
      if (live.current.blocked || (typing(e.target) && !["files", "help", "wider", "narrower"].includes(c.id))) return;
      e.stopPropagation();
      live.current.run(c.id);
    };
    // Last in line: an open comment or popup closes first.
    const onEsc = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !e.defaultPrevented && !typing(e.target)) live.current.onEscape();
    };
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("keydown", onEsc);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("keydown", onEsc);
    };
  }, []);
}
