import type { ReactNode } from "react";
import { keysOf, type CommandId } from "../keys";

interface ModeProps {
  id: CommandId;
  className: string;
  /** What it is called for those who cannot see it. */
  label: string;
  word?: string;
  title: string;
  /** Missing for an action that is over at once. */
  on?: boolean;
  lit?: boolean;
  /** Why it has no use here; a click says so. */
  off?: string;
  onClick: () => void;
  children: ReactNode;
}

/** A button with its key on it. It takes no focus, so the code keeps its cursor and its highlighted name. */
function Mode({ id, className, label, word, title, on, lit, off, onClick, children }: ModeProps) {
  return (
    <button className={`mode ${className}${on || lit ? " lit" : ""}`} aria-label={label} aria-pressed={on} aria-disabled={!!off} title={off || `${title} (${keysOf(id)})`} onMouseDown={(e) => e.preventDefault()} onClick={onClick}>
      <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden>
        {children}
      </svg>
      {word && <span className="mode-word">{word}</span>}
      <kbd>{keysOf(id)}</kbd>
    </button>
  );
}

interface Props {
  whole: boolean;
  /** Why the file cannot be shown whole. */
  noWhole: string;
  only: boolean;
  noOnly: string;
  located: boolean;
  onWhole: () => void;
  onOnly: () => void;
  onLocate: () => void;
  /** Missing outside of an editor. */
  onEditor?: () => void;
}

/** The ways to look at the file on screen, always in one place; those in use are lit. */
export function ViewModes({ whole, noWhole, only, noOnly, located, onWhole, onOnly, onLocate, onEditor }: Props) {
  return (
    <div className="view-modes" role="group" aria-label="How to show the file">
      <Mode id="whole" className="whole-file" label="Whole file" word="Whole" on={whole} off={noWhole} title={whole ? "Back to the change, with what was deleted" : "The file as it is now: new lines are marked, deleted ones are left out"} onClick={onWhole}>
        <path d="M3.5 1.5h6l3 3v10h-9zM6 7h4M6 9.5h4M6 12h4" />
      </Mode>
      <Mode id="only" className="only-name" label="Only the highlighted name" word="Same name" on={only} off={noOnly} title={only ? "Back to all lines, also with Esc" : "Only the lines with the highlighted name. Click to switch, or hold the key"} onClick={onOnly}>
        <path d="M2 2.5h12M2 13.5h12M4 8h8M8 4v1.5M8 12v-1.5" />
      </Mode>
      <Mode id="locate" className="tab-locate" label="Show in all files" lit={located} title="Show this file among all files of the project" onClick={onLocate}>
        <circle cx="8" cy="8" r="5" />
        <path d="M8 1v4M8 11v4M1 8h4M11 8h4" />
      </Mode>
      {onEditor && (
        <Mode id="editor" className="in-editor" label="Open in the editor" title="Open this line in the editor, to change it" onClick={onEditor}>
          <path d="M9 2h5v5M14 2 7.5 8.5M12 9.5v4H2.5V4h4" />
        </Mode>
      )}
    </div>
  );
}
