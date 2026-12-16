import { useEffect, useRef, type RefObject } from "react";

/**
 * Shows a row that does not fit into the panel whole while the mouse is on it:
 * at once, in place, and over whatever is to the right of the panel.
 * What is shown is a copy; it hands every click to the same place in the real row.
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
      out.removeAttribute("title");
    };
    const show = (next: HTMLElement) => {
      const name = next.querySelector<HTMLElement>(".fname");
      const cut = (e: HTMLElement): boolean => e.scrollWidth > e.clientWidth || [...e.children].some((c) => cut(c as HTMLElement));
      if (!name || !cut(name)) return hide();
      row = next;
      const r = next.getBoundingClientRect();
      const copy = next.cloneNode(true) as HTMLElement;
      copy.removeAttribute("title");
      out.title = next.title;
      copy.classList.add("row-full");
      Object.assign(copy.style, { left: `${r.left}px`, top: `${r.top}px`, minWidth: `${r.width}px`, maxWidth: `${window.innerWidth - r.left - 8}px` });
      out.replaceChildren(copy);
    };
    /** The element of the real row that the copied one stands for. */
    const real = (copied: EventTarget | null): HTMLElement | null => {
      const way: number[] = [];
      let e = copied as Element | null;
      for (; e && e.parentElement !== out; e = e.parentElement) way.unshift([...(e.parentElement?.children ?? [])].indexOf(e));
      return e && way.reduce<Element | null>((at, i) => at?.children[i] ?? null, row) as HTMLElement | null;
    };

    const onOver = (e: MouseEvent) => {
      const at = e.target as Element;
      if (out.contains(at)) return;
      if (el.contains(at)) {
        const next = at.closest<HTMLElement>(".tree-row");
        if (!next) hide();
        else if (next !== row) show(next);
      } else if (!at.closest(".edge-left")) hide(); // the splitter lies across the copy
    };
    const onDown = (e: MouseEvent) => {
      if (!out.contains(e.target as Element)) {
        if (!el.contains(e.target as Element)) hide();
        return;
      }
      // The focus goes where a click on the real row would put it.
      e.preventDefault();
      real(e.target)?.closest<HTMLElement>("button, [tabindex]")?.focus({ preventScroll: true });
    };
    const onClick = (e: MouseEvent) => {
      real(e.target)?.dispatchEvent(new MouseEvent(e.type, e));
    };
    const onWheel = (e: WheelEvent) => {
      const list = row?.closest(".route-tree, .file-tree");
      hide();
      list?.scrollBy({ top: e.deltaY * (e.deltaMode === WheelEvent.DOM_DELTA_LINE ? 16 : 1) });
    };
    // A click may mark, open or select the row: copy it again once it has changed.
    const changes = new MutationObserver(() => {
      if (!row) return;
      if (row.isConnected) show(row);
      else hide();
    });

    document.addEventListener("mouseover", onOver);
    document.addEventListener("mousedown", onDown, true);
    document.documentElement.addEventListener("mouseleave", hide);
    el.addEventListener("scroll", hide, true);
    out.addEventListener("click", onClick);
    out.addEventListener("dblclick", onClick);
    out.addEventListener("wheel", onWheel, { passive: true });
    changes.observe(el, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ["class"] });
    return () => {
      document.removeEventListener("mouseover", onOver);
      document.removeEventListener("mousedown", onDown, true);
      document.documentElement.removeEventListener("mouseleave", hide);
      el.removeEventListener("scroll", hide, true);
      out.removeEventListener("click", onClick);
      out.removeEventListener("dblclick", onClick);
      out.removeEventListener("wheel", onWheel);
      changes.disconnect();
    };
  }, [panel]);

  return <div ref={box} aria-hidden />;
}
