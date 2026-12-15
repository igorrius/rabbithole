import { useEffect } from "react";

const typing = (t: EventTarget | null) => t instanceof HTMLElement && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.tagName === "SELECT");

/** Global (non-editor) shortcuts. Editor-local keys (F7, F12, C, R) live in CodeMirror keymaps. */
export function useGlobalKeys(handlers: { quickOpen: () => void; back: () => void; forward: () => void }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented) return; // the editor or a popup used the key
      if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === "p") {
        e.preventDefault();
        handlers.quickOpen();
      } else if (e.altKey && e.key === "ArrowLeft") {
        e.preventDefault(); // never let the browser leave the review
        handlers.back();
      } else if (e.altKey && e.key === "ArrowRight") {
        e.preventDefault();
        handlers.forward();
      } else if (e.key === "Escape" && !typing(e.target)) {
        handlers.back();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [handlers]);
}
