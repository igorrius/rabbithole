import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { DEFAULTS, MIN_WIDTH, bottomHeight, panelWidth, parseSizes, routesShare, sizesCookie, type Sizes } from "./sizes";
import { FullRow } from "./FullRow";
import { Splitter } from "./Splitter";

interface Props {
  header: ReactNode;
  routes: ReactNode;
  files: ReactNode;
  center: ReactNode;
  right: ReactNode;
  bottom: ReactNode;
}

/** IDE layout: header, left explorer (routes over files), center editor, right guide, bottom panel. */
export function Layout({ header, routes, files, center, right, bottom }: Props) {
  const [sizes, setSizes] = useState<Sizes>(() => parseSizes(document.cookie));
  const [win, setWin] = useState({ w: window.innerWidth, h: window.innerHeight });
  const sidebar = useRef<HTMLElement>(null);
  const top = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onResize = () => setWin({ w: window.innerWidth, h: window.innerHeight });
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  // Saved once the dragging pauses, not on every move.
  useEffect(() => {
    const t = setTimeout(() => (document.cookie = sizesCookie(sizes)), 200);
    return () => clearTimeout(t);
  }, [sizes]);

  const set = (change: Sizes) => setSizes((s) => ({ ...s, ...change }));

  // What fits into the window now; the saved sizes come back when it grows.
  const rightPx = panelWidth(sizes.right ?? DEFAULTS.right, win.w, MIN_WIDTH);
  const leftPx = panelWidth(sizes.left ?? DEFAULTS.left, win.w, rightPx);
  const bottomPx = bottomHeight(sizes.bottom ?? DEFAULTS.bottom, win.h);

  return (
    <div className="ide" style={{ "--left": `${leftPx}px`, "--right": `${rightPx}px`, "--bottom": `${bottomPx}px` } as CSSProperties}>
      <header className="ide-header">{header}</header>
      <aside className="ide-left" ref={sidebar}>
        <div className="ide-routes" ref={top} style={sizes.routes ? { flexBasis: `${sizes.routes * 100}%`, maxHeight: "none" } : undefined}>
          {routes}
        </div>
        <Splitter
          axis="y"
          label="Resize routes and changed files"
          measure={() => top.current!.offsetHeight}
          onResize={(px) => set({ routes: routesShare(px, sidebar.current!.clientHeight) })}
          onReset={() => set({ routes: undefined })}
        />
        {files}
      </aside>
      <FullRow panel={sidebar} />
      <main className="ide-center">{center}</main>
      <aside className="ide-right">{right}</aside>
      <section className="ide-bottom">{bottom}</section>
      <Splitter
        axis="x"
        className="edge-left"
        label="Resize sidebar"
        measure={() => leftPx}
        onResize={(px) => set({ left: panelWidth(px, win.w, rightPx) })}
        onReset={() => set({ left: undefined })}
      />
      <Splitter
        axis="x"
        after
        className="edge-right"
        label="Resize guide"
        measure={() => rightPx}
        onResize={(px) => set({ right: panelWidth(px, win.w, leftPx) })}
        onReset={() => set({ right: undefined })}
      />
      <Splitter
        axis="y"
        after
        className="edge-bottom"
        label="Resize comments and report"
        measure={() => bottomPx}
        onResize={(px) => set({ bottom: bottomHeight(px, win.h) })}
        onReset={() => set({ bottom: undefined })}
      />
    </div>
  );
}
