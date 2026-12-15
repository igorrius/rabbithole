import { useEffect, useRef, type RefObject } from "react";

/**
 * Shows a row that does not fit into the panel whole while the mouse is on it:
 * at once, in place, and over whatever is to the right of the panel.
 */
export function FullRow({ panel }: { panel: RefObject<HTMLElement | null> }) {
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = panel.current;
    const out = box.current;
    if (!el || !out) return;
    let row: HTMLElement | null = null;

    const hide = () => {
      row = null;
      out.replaceChildren();
    };
    const show = (next: HTMLElement) => {
      const name = next.querySelector<HTMLElement>(".fname");
      const cut = (e: HTMLElement): boolean => e.scrollWidth > e.clientWidth || [...e.children].some((c) => cut(c as HTMLElement));
      if (!name || !cut(name)) return hide();
      row = next;
      const r = next.getBoundingClientRect();
      const copy = next.cloneNode(true) as HTMLElement;
      copy.removeAttribute("title");
      copy.classList.add("row-full");
      Object.assign(copy.style, { left: `${r.left}px`, top: `${r.top}px`, minWidth: `${r.width}px`, maxWidth: `${window.innerWidth - r.left - 8}px` });
      out.replaceChildren(copy);
    };
    const onOver = (e: MouseEvent) => {
      const next = (e.target as Element).closest<HTMLElement>(".tree-row");
      if (!next) hide();
      else if (next !== row) show(next);
    };
    // A click may mark, open or select the row: copy it again once it has changed.
    const changes = new MutationObserver(() => {
      if (!row) return;
      if (row.isConnected) show(row);
      else hide();
    });

    el.addEventListener("mouseover", onOver);
    el.addEventListener("mouseleave", hide);
    el.addEventListener("scroll", hide, true);
    changes.observe(el, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ["class"] });
    return () => {
      el.removeEventListener("mouseover", onOver);
      el.removeEventListener("mouseleave", hide);
      el.removeEventListener("scroll", hide, true);
      changes.disconnect();
    };
  }, [panel]);

  return <div ref={box} aria-hidden />;
}
