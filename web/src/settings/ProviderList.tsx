import type { ProviderInfo } from "../types";
import { providerAdvice, providerState } from "./settings";

interface Props {
  /** null while they are checked for the first time. */
  providers: ProviderInfo[] | null;
  checking: boolean;
  busy: boolean;
  onCheck: () => void;
  onRetention: (provider: string, allow: boolean) => void;
}

/** Every provider with its state and what helps. */
export function ProviderList({ providers, checking, busy, onCheck, onRetention }: Props) {
  return (
    <section className="settings-providers" aria-label="Providers">
      <div className="settings-head">
        <span>Providers</span>
        <button type="button" className="guide-link" disabled={checking} title="Looks at the providers again and loads their models" onClick={onCheck}>
          {checking ? "Checking…" : "Check again"}
        </button>
      </div>
      {providers?.map((p) => {
        const advice = providerAdvice(p);
        return (
          <div key={p.id} className="settings-provider">
            <div className="settings-provider-name">
              <span className={advice ? (p.status.problem === "not-set-up" ? "ctx-dim" : "settings-bad") : "settings-ok"} aria-hidden="true">
                {advice ? "○" : "●"}
              </span>
              <span title={`${p.status.program} ${p.status.version}`.trim() || undefined}>{p.name}</span>
              <span className={advice && p.status.problem !== "not-set-up" ? "settings-bad" : "ctx-dim"}>{providerState(p)}</span>
              {p.experimental && (
                <span className="ctx-dim" title="Tried less than Claude. Please report what does not work.">
                  experimental
                </span>
              )}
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
    </section>
  );
}
