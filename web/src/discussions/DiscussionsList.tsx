import { useState } from "react";
import type { CodeLinks } from "../guide/names";
import { PathText } from "../nav/PathText";
import type { Discussion } from "../types";
import { DiscussionCard } from "./DiscussionCard";
import { toCheck } from "./discussions";
import type { Discussions } from "./useDiscussions";

interface Props {
  /** What people call the merge request. */
  name: string;
  service: string;
  discussions: Discussions;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onJump: (d: Discussion) => void;
  /** Whether the guide can check them. */
  canCheck: boolean;
}

/** All discussions of the merge request by file, general ones first. */
export function DiscussionsList({ name, service, discussions: { on, list, problem, busy, refresh, check, checking, checkProblem, resolve, reply }, links, onOpen, onJump, canCheck }: Props) {
  const [showResolved, setShowResolved] = useState(false);
  if (!on) return null;
  const open = list.filter((d) => !d.resolved);
  const resolved = list.filter((d) => d.resolved);

  const group = (some: Discussion[]) =>
    [...new Set(some.map((d) => d.path))].map((path) => (
      <div key={path}>
        {path ? <PathText path={path} className="cp-path" /> : <div className="cp-path talk-general">About the whole change</div>}
        {some
          .filter((d) => d.path === path)
          .map((d) => (
            <div key={d.id} className="talk-row">
              {d.line > 0 ? (
                <button className="cp-line talk-place" title="Show the line" onClick={() => onJump(d)}>
                  {d.side === "old" ? "−" : ""}
                  {d.line}
                </button>
              ) : (
                <span />
              )}
              <DiscussionCard d={d} service={service} links={links} onOpen={onOpen} onResolve={resolve} onReply={reply} />
            </div>
          ))}
      </div>
    ));

  return (
    <div className="talks">
      <div className="talk-head">
        <span className="panel-title">
          Discussions in {name} ({open.length})
        </span>
        <span className="talk-tools">
          {canCheck && (checking || toCheck(list).length > 0) && (
            <button className="guide-small" onClick={check} disabled={checking} title="The guide reads the open discussions and the code. It only proposes: you resolve.">
              {checking ? "Checking…" : "Check what is fixed"}
            </button>
          )}
          <button className="guide-small" onClick={() => void refresh()} disabled={busy}>
            {busy ? "Reading…" : "Refresh"}
          </button>
        </span>
      </div>
      {problem && (
        <div className="talk-problem" role="status">
          The discussions could not be read: {problem}
        </div>
      )}
      {checkProblem && (
        <div className="talk-problem" role="status">
          {checkProblem}
        </div>
      )}
      {!problem && !busy && list.length === 0 && <div className="talk-none">Nobody has written anything there yet.</div>}
      {group(open)}
      {resolved.length > 0 && (
        <>
          <button className="guide-toggle panel-title" onClick={() => setShowResolved(!showResolved)} aria-expanded={showResolved}>
            {showResolved ? "▾" : "▸"} Resolved ({resolved.length})
          </button>
          {showResolved && <div className="outdated">{group(resolved)}</div>}
        </>
      )}
    </div>
  );
}
