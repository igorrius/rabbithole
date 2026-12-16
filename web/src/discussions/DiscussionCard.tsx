import { useState } from "react";
import type { CodeLinks } from "../guide/names";
import { Rendered } from "../guide/Rendered";
import type { Discussion, DiscussionNote } from "../types";
import { beginning, plain, replies } from "./discussions";

interface Props {
  d: Discussion;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  /** Unfolded from the start. */
  initial?: boolean;
  onToggle?: (open: boolean) => void;
}

function When({ note }: { note: DiscussionNote }) {
  const at = new Date(note.createdAt);
  return (
    <a href={note.link} target="_blank" rel="noreferrer" title={`${at.toLocaleString()}\nOpen it on the website`}>
      {at.toLocaleDateString(undefined, { day: "numeric", month: "short" })}
    </a>
  );
}

/** What other people have written: one line until it is unfolded. */
export function DiscussionCard({ d, links, onOpen, initial = false, onToggle }: Props) {
  const [open, setOpen] = useState(initial);
  const more = replies(d);
  return (
    <div className="talk-card" onMouseDown={(e) => e.stopPropagation()}>
      <button
        className="talk-line"
        aria-expanded={open}
        title={open ? "Fold" : "Read the discussion"}
        onClick={() => {
          setOpen(!open);
          onToggle?.(!open);
        }}
      >
        <span className="talk-caret">{open ? "▾" : "▸"}</span>
        <span className="talk-author">{d.notes[0].author}</span>
        <span className="talk-text">{open ? "" : beginning(d.notes[0].body)}</span>
        {d.outdated && <span className="outdated-badge">the line has changed</span>}
        {more && <span className="talk-more">{more}</span>}
      </button>
      {open &&
        d.notes.map((n, i) => (
          <div key={i} className="talk-note">
            <div className="talk-by">
              <b>{n.author}</b> <When note={n} />
            </div>
            <div className="guide-answer">
              <Rendered text={plain(n.body)} links={links} onOpen={onOpen} near={{ path: d.path, line: d.side === "new" ? d.line : 0 }} />
            </div>
          </div>
        ))}
    </div>
  );
}
