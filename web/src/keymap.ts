import { useEffect } from "react";

/** Global (non-editor) shortcuts. Editor-local keys (F7, C, R) live in CodeMirror keymaps. */
export function useGlobalKeys(handlers: { quickOpen: () => void }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === "p") {
        e.preventDefault();
        handlers.quickOpen();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [handlers]);
}
