import { useEffect, useRef } from "react";
import { DoubleShift } from "./doubleShift";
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
    const shift = new DoubleShift();
    const onShift = (e: KeyboardEvent) => {
      if (shift.key(e) && !live.current.blocked) live.current.run("files");
    };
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
    window.addEventListener("keydown", onShift, true);
    window.addEventListener("keyup", onShift, true);
    // Shift with the mouse, or released in another window, is no tap.
    window.addEventListener("mousedown", shift.reset, true);
    window.addEventListener("wheel", shift.reset, { capture: true, passive: true });
    window.addEventListener("blur", shift.reset);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("keydown", onEsc);
    return () => {
      window.removeEventListener("keydown", onShift, true);
      window.removeEventListener("keyup", onShift, true);
      window.removeEventListener("mousedown", shift.reset, true);
      window.removeEventListener("wheel", shift.reset, true);
      window.removeEventListener("blur", shift.reset);
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("keydown", onEsc);
    };
  }, []);
}
