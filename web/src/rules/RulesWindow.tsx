import { useCallback, useEffect, useState, type KeyboardEvent } from "react";
import type { Api } from "../api";
import { CodeEditor } from "../modules/CodeEditor";
import type { Rule, RuleDraft, RulePlace } from "../types";

interface Props {
  api: Api;
  onClose: () => void;
  onOpen: (p: RulePlace) => void;
  /** Lets the guide write or change a rule; absent if it cannot. */
  onWrite?: (r?: Rule) => void;
  /** Rules or drafts are other ones now. */
  onChanged: () => void;
}

const writtenBy = (by: string) => (by === "you" ? "Added by you" : `Written by ${by}`);
const places = (n: number) => `${n} ${n === 1 ? "place" : "places"}`;

/** Agreements of the team: what they are, where they come from, and what waits for a decision. */
export function RulesWindow({ api, onClose, onOpen, onWrite, onChanged }: Props) {
  const [all, setAll] = useState<{ rules: Rule[]; drafts: RuleDraft[] } | null>(null);
  const [picked, setPicked] = useState("");
  /** The rule whose code is edited; "" is a new one. */
  const [editing, setEditing] = useState<string | null>(null);
  const [problem, setProblem] = useState("");
  const load = useCallback(() => api.rules().then(setAll), [api]);
  useEffect(() => {
    load().catch((e) => setProblem(String(e.message ?? e)));
  }, [load]);

  const draft = all?.drafts.find((d) => d.id === picked) ?? (picked ? undefined : all?.drafts[0]);
  const rule = draft ? undefined : (all?.rules.find((r) => r.id === picked) ?? all?.rules[0]);
  const act = async (what: Promise<{ id: string } | void>) => {
    setProblem("");
    try {
      const done = await what;
      await load();
      setPicked(done?.id ?? "");
      onChanged();
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
  };
  const onKeyDown = (e: KeyboardEvent) => {
    e.stopPropagation();
    if (e.key === "Escape" && editing === null) onClose();
  };

  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div className="modules rules" role="dialog" aria-label="Rules of your own" tabIndex={-1} ref={(e) => void (e && !e.contains(document.activeElement) && e.focus())} onMouseDown={(e) => e.stopPropagation()} onKeyDown={onKeyDown}>
        <div className="modules-head">
          <b>Rules of your own</b>
          <span className="crumb-gap" />
          <button className="primary" disabled={!onWrite} onClick={() => onWrite?.()} title={onWrite ? "Say in plain words what your team has agreed on. The guide writes the rule and tries it on this code; you decide." : "Set up the guide first: it writes rules"}>
            Write with the guide
          </button>
        </div>
        <div className="modules-about">A rule checks an agreement of your team in every change and puts markers where it is broken. The buttons in the Markers tab turn it off and on.</div>
        <div className="modules-body">
          <div className="modules-list">
            {all && all.drafts.length > 0 && (
              <div className="module-drafts">
                <b>{all.drafts.length === 1 ? "1 draft is waiting for you" : `${all.drafts.length} drafts are waiting for you`}</b>
                {all.drafts.map((d) => (
                  <button key={d.id} aria-pressed={d === draft} onClick={() => setPicked(d.id)}>
                    {d.found.info.name}: finds {places(d.found.places.length)} in this change
                  </button>
                ))}
              </div>
            )}
            {all?.rules.map((r) => (
              <div key={r.id} className={`module-row${r === rule ? " sel" : ""}`} onClick={() => setPicked(r.id)}>
                <span className="module-name">
                  <span>
                    <b>{r.name}</b>
                  </span>
                  <span className="ctx-dim">{r.description || writtenBy(r.by)}</span>
                </span>
                <span className="ctx-dim">{r.problem ? "problem" : ""}</span>
              </div>
            ))}
            {all?.rules.length === 0 && all.drafts.length === 0 && <div className="empty">There are no rules yet. Think of what you write in reviews again and again.</div>}
            <button className="guide-small modules-code" onClick={() => setEditing("")}>
              Add a rule from code…
            </button>
          </div>
          {editing !== null ? (
            <CodeEditor
              key={editing}
              code={all?.rules.find((r) => r.id === editing)?.code}
              example={api.ruleExample}
              functions="info and check"
              onCancel={() => setEditing(null)}
              onSave={async (code) => {
                const { id } = await (editing ? api.changeRule(editing, code) : api.addRule(code));
                setEditing(null);
                await act(Promise.resolve({ id }));
              }}
            />
          ) : draft ? (
            <DraftDetail key={draft.id} d={draft} onOpen={onOpen} onAccept={() => void act(api.acceptRule(draft.id))} onDiscard={() => void act(api.discardDraft(draft.id))} />
          ) : (
            rule && (
              <RuleDetail
                key={rule.id}
                r={rule}
                onWrite={onWrite && (() => onWrite(rule))}
                onEdit={() => setEditing(rule.id)}
                onRestore={() => void act(api.restoreRule(rule.id))}
                onDelete={() => void act(api.deleteRule(rule.id).then(() => {}))}
              />
            )
          )}
        </div>
        {problem && (
          <div className="modules-foot" role="status">
            <span>{problem}</span>
          </div>
        )}
      </div>
    </div>
  );
}

function DraftDetail({ d, onOpen, onAccept, onDiscard }: { d: RuleDraft; onOpen: Props["onOpen"]; onAccept: () => void; onDiscard: () => void }) {
  const [showCode, setShowCode] = useState(false);
  const { info, places: here, all, examples } = d.found;
  const row = (p: RulePlace, i: number) => (
    <button key={i} className="module-found rule-place" onClick={() => onOpen(p)}>
      <span>{p.text}</span>
      <span className="ctx-dim">{`${p.path}:${p.line}`}</span>
    </button>
  );
  return (
    <div className="module-detail">
      <h3>{info.name}</h3>
      <div className="ctx-dim">
        Draft written by {d.by}
        {d.rule && `, a new version of ${d.was || d.rule}`}. It is not used yet.
      </div>
      <p>{info.description}</p>
      <div className="panel-title">In this change · {here.length}</div>
      {here.length === 0 && <div className="ctx-dim">This change keeps the agreement.</div>}
      {here.map(row)}
      <div className="panel-title">In the whole code · {all}</div>
      <div className="ctx-dim">{all === 0 ? "Nothing in the code breaks it." : "This is how often it would speak up if all of the code were new. Many places may mean that the rule is wrong, or the agreement is not kept."}</div>
      {examples.slice(0, 10).map(row)}
      <div className="panel-title">Can do</div>
      <div>Only point at places in a change. No files, no network.</div>
      <div className="comment-actions module-actions">
        <button className="primary" onClick={onAccept} title="Keeps the rule for all reviews and checks this change">
          Turn on
        </button>
        <button onClick={onDiscard}>Discard</button>
        <button onClick={() => setShowCode(!showCode)}>{showCode ? "Hide code" : "Show code"}</button>
      </div>
      {showCode && <pre className="module-code">{d.code}</pre>}
    </div>
  );
}

function RuleDetail({ r, onWrite, onEdit, onRestore, onDelete }: { r: Rule; onWrite?: () => void; onEdit: () => void; onRestore: () => void; onDelete: () => void }) {
  const [sure, setSure] = useState(false);
  return (
    <div className="module-detail">
      <h3>{r.name}</h3>
      <div className="ctx-dim">{`${writtenBy(r.by)} · ${new Date(r.changedAt).toLocaleDateString()} · version ${r.version}`}</div>
      {r.problem && <div className="guide-problem">It cannot be used: {r.problem}</div>}
      <p>{r.description}</p>
      <div className="comment-actions module-actions">
        {onWrite && <button onClick={onWrite}>Ask the guide to change it</button>}
        <button onClick={onEdit}>Change the code</button>
        {r.previous && <button onClick={onRestore}>Back to the previous version</button>}
        {sure ? (
          <>
            <button className="danger" onClick={onDelete}>
              Delete for all reviews
            </button>
            <button onClick={() => setSure(false)}>Keep</button>
          </>
        ) : (
          <button className="danger" onClick={() => setSure(true)}>
            Delete…
          </button>
        )}
      </div>
      <pre className="module-code">{r.code}</pre>
    </div>
  );
}
