import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { DEFAULT_LEFT, leftWidth, parseSizes, routesShare, sizesCookie, type Sizes } from "./sizes";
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
  const [windowWidth, setWindowWidth] = useState(window.innerWidth);
  const sidebar = useRef<HTMLElement>(null);
  const top = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onResize = () => setWindowWidth(window.innerWidth);
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  // Saved once the dragging pauses, not on every move.
  useEffect(() => {
    const t = setTimeout(() => (document.cookie = sizesCookie(sizes)), 200);
    return () => clearTimeout(t);
  }, [sizes]);

  const set = (change: Sizes) => setSizes((s) => ({ ...s, ...change }));

  return (
    <div className="ide" style={{ "--left": `${leftWidth(sizes.left ?? DEFAULT_LEFT, windowWidth)}px` } as CSSProperties}>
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
        <Splitter
          axis="x"
          label="Resize sidebar"
          measure={() => sidebar.current!.offsetWidth}
          onResize={(px) => set({ left: leftWidth(px, window.innerWidth) })}
          onReset={() => set({ left: undefined })}
        />
      </aside>
      <main className="ide-center">{center}</main>
      <aside className="ide-right">{right}</aside>
      <section className="ide-bottom">{bottom}</section>
    </div>
  );
}
