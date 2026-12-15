import type { ReactNode } from "react";

interface Props {
  header: ReactNode;
  left: ReactNode;
  center: ReactNode;
  right: ReactNode;
  bottom: ReactNode;
}

/** IDE layout: header, left explorer, center editor, right guide, bottom panel. */
export function Layout({ header, left, center, right, bottom }: Props) {
  return (
    <div className="ide">
      <header className="ide-header">{header}</header>
      <aside className="ide-left">{left}</aside>
      <main className="ide-center">{center}</main>
      <aside className="ide-right">{right}</aside>
      <section className="ide-bottom">{bottom}</section>
    </div>
  );
}
