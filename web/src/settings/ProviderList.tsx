import { useState } from "react";
import type { ProviderInfo } from "../types";
import { usable } from "./models";
import { providerAdvice, providerState } from "./settings";

interface Props {
  /** null while they are checked for the first time. */
  providers: ProviderInfo[] | null;
  checking: boolean;
  busy: boolean;
  onCheck: () => void;
  onRetention: (provider: string, allow: boolean) => void;
}

/** The connected providers with their state and what helps; how to connect others is folded away. */
export function ProviderList({ providers, checking, busy, onCheck, onRetention }: Props) {
  const connected = usable(providers ?? []);
  const others = (providers ?? []).filter((p) => !connected.includes(p));
  return (
    <section className="settings-providers" aria-label="Providers">
      <div className="settings-head">
        <span>Providers</span>
        <button type="button" className="guide-link" disabled={checking} title="Looks at the providers again and loads their models" onClick={onCheck}>
          {checking ? "Checking…" : "Check again"}
        </button>
      </div>
      {connected.map((p) => {
        const advice = providerAdvice(p);
        return (
          <div key={p.id} className="settings-provider">
            <div className="settings-provider-name">
              <span className={advice ? "settings-bad" : "settings-ok"} aria-hidden="true">
                {advice ? "○" : "●"}
              </span>
              <span title={`${p.status.program} ${p.status.version}`.trim() || undefined}>{p.name}</span>
              <span className={advice ? "settings-bad" : "ctx-dim"}>{providerState(p)}</span>
              <Experimental of={p} />
            </div>
            {advice && <div className="settings-note">{advice.text}</div>}
            {advice?.command && <code className="settings-command">{advice.command}</code>}
            {p.allowRetention !== undefined && !advice && (
              <label className="settings-check" title="Your code goes only to services that promise not to keep it. Fewer models can be chosen. This applies to every review.">
                <input type="checkbox" checked={!p.allowRetention} disabled={busy} onChange={(e) => onRetention(p.id, !e.target.checked)} /> Only services that keep no data
              </label>
            )}
            {p.modelsError && !advice && (
              <div className="settings-note">
                {p.models.length > 0 ? "The list of models may be old" : "The list of models could not be loaded, but you can type a name under Other…"} ({p.modelsError})
              </div>
            )}
          </div>
        );
      })}
      {others.length > 0 && <Connect providers={others} first={connected.length === 0} />}
    </section>
  );
}

/** How to connect more providers: few people need it often, so it is open by itself only while there is none. */
function Connect({ providers, first }: { providers: ProviderInfo[]; first: boolean }) {
  /** null until the user decides. */
  const [wanted, setWanted] = useState<boolean | null>(null);
  const open = wanted ?? first;
  return (
    <>
      <div>
        <button type="button" className="guide-toggle" aria-expanded={open} onClick={() => setWanted(!open)}>
          {open ? "▾" : "▸"} Connect a provider
        </button>
      </div>
      {open && (
        <>
          <div className="settings-note">Run the command of the one you want in a terminal, then press Check again.</div>
          {providers.map((p) => (
            <div key={p.id} className="settings-provider">
              <div className="settings-provider-name">
                <span className="ctx-dim" aria-hidden="true">
                  ○
                </span>
                <span>{p.name}</span>
                <Experimental of={p} />
              </div>
              <code className="settings-command">{p.status.fix}</code>
            </div>
          ))}
        </>
      )}
    </>
  );
}

const Experimental = ({ of }: { of: ProviderInfo }) =>
  of.experimental && (
    <span className="ctx-dim" title="Tried less than Claude. Please report what does not work.">
      experimental
    </span>
  );
