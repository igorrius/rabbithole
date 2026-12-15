import { useState } from "react";
import type { CommentKind, Hint } from "../types";
import type { CodeLinks } from "../guide/names";
import { Linked } from "../guide/Rendered";
import { hintMark, hintName } from "../guide/hints";
import { CommentBox } from "./CommentBox";

interface Props {
  hint: Hint;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onComment: (kind: CommentKind, body: string) => Promise<void>;
  onDismiss: () => void;
}

/** A note of the guide under its line. It is not a comment until the reviewer makes it one. */
export function HintCard({ hint, links, onOpen, onComment, onDismiss }: Props) {
  const [editing, setEditing] = useState(false);
  if (editing)
    return <CommentBox initialKind={hint.kind === "question" ? "question" : "remark"} initialBody={hint.text} onSave={onComment} onCancel={() => setEditing(false)} />;
  return (
    <div className={`hint-card hint-${hint.kind}`} onMouseDown={(e) => e.stopPropagation()}>
      <span className="hint-mark" title="Suggested by the guide, not part of the report">
        {hintMark[hint.kind]} {hintName[hint.kind]}
      </span>
      <span className="comment-body">
        <Linked text={hint.text} links={links} onOpen={onOpen} near={{ path: hint.path, line: hint.line }} />
      </span>
      <span className="hint-tools">
        <button onClick={() => setEditing(true)} title="Edit it and keep it as your comment">
          Comment
        </button>
        <button onClick={onDismiss} title="Not useful, or checked">
          Dismiss
        </button>
      </span>
    </div>
  );
}
