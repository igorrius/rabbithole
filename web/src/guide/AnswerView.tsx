import { advice, lookingUp, price, type Answer } from "./answer";
import type { CodeLinks, Near } from "./names";
import { Rendered } from "./Rendered";

interface Props {
  a: Answer;
  near: Near;
  links: CodeLinks;
  onOpen: (path: string, line: number) => void;
  onSettings: () => void;
  onRetry?: () => void;
}

/** What an answer has cost, if it is known. */
export function Cost({ of }: { of: number }) {
  return of > 0 ? (
    <div className="guide-cost" title="What the provider charged for this answer">
      {price(of)}
    </div>
  ) : null;
}

/** An answer on its way, finished, or the problem that came instead. */
export function AnswerView({ a, near, links, onOpen, onSettings, onRetry }: Props) {
  const help = a.state === "error" ? advice(a.problem, a.detail) : null;
  return (
    <div className="guide-answer" aria-busy={a.state === "running"}>
      {a.text && <Rendered text={a.text} onOpen={onOpen} links={links} near={near} />}
      {a.state === "running" && (!a.text || a.tool !== null) && <div className="guide-wait" role="status">{lookingUp(a.tool)}</div>}
      {a.state !== "running" && <Cost of={a.cost} />}
      {help && (
        <div className="guide-problem">
          <div>{help.text}</div>
          {help.command && <code className="settings-command">{help.command}</code>}
          <span className="settings-actions">
            {help.settings && <button onClick={onSettings}>Open settings</button>}
            {onRetry && <button onClick={onRetry}>Try again</button>}
          </span>
        </div>
      )}
    </div>
  );
}
