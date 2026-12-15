import { useState } from "react";
import type { CommentKind, Hint } from "../types";
import { Short } from "../guide/Rendered";
import { CommentBox } from "./CommentBox";

interface Props {
  hint: Hint;
  onComment: (kind: CommentKind, body: string) => Promise<void>;
  onDismiss: () => void;
}

/** A note of the guide under its line. It is not a comment until the reviewer makes it one. */
export function HintCard({ hint, onComment, onDismiss }: Props) {
  const [editing, setEditing] = useState(false);
  if (editing)
    return <CommentBox initialKind={hint.kind === "question" ? "question" : "remark"} initialBody={hint.text} onSave={onComment} onCancel={() => setEditing(false)} />;
  return (
    <div className="hint-card" onMouseDown={(e) => e.stopPropagation()}>
      <span className="hint-mark" title="Suggested by the guide, not part of the report">
        {hint.kind === "question" ? "?" : "⚠"} Guide
      </span>
      <span className="comment-body">
        <Short text={hint.text} />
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
