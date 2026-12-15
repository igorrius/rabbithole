import { useState } from "react";
import { createPortal } from "react-dom";
import type { Api } from "../api";
import { PickPopup, type PickRow } from "../nav/PickPopup";
import type { ModelRef, ProviderInfo } from "../types";
import { aboutModel, checkResult, modelName, modelRows, usable } from "./models";

interface Props {
  api: Api;
  label: string;
  /** null: the same model as above. */
  value: ModelRef | null;
  /** Offers "the same as above". */
  canFollow?: boolean;
  /** null while they are checked for the first time. */
  providers: ProviderInfo[] | null;
  recent: ModelRef[];
  onChange: (v: ModelRef | null) => void;
}

type Checked = { of: ModelRef; result: ReturnType<typeof checkResult> | null };

const SAME_ROW: PickRow = { text: "The same as above", place: "", note: "" };

/** A model of any provider: found by a few letters, or typed, and tried with one click. */
export function ModelChoice({ api, label, value, canFollow = false, providers, recent, onChange }: Props) {
  const [picking, setPicking] = useState(false);
  /** The choice before a name is typed. */
  const [before, setBefore] = useState<{ value: ModelRef | null } | null>(null);
  const [checked, setChecked] = useState<Checked | null>(null);
  const from = usable(providers ?? []);
  const known = providers ?? [];
  const about = checked && value && checked.of.provider === value.provider && checked.of.id === value.id ? checked : null;

  const check = async (of: ModelRef) => {
    const show = (result: Checked["result"]) => setChecked((now) => (now?.of === of ? { of, result } : now));
    setChecked({ of, result: null });
    try {
      show(checkResult(await api.checkModel(of)));
    } catch (e) {
      show({ ok: false, text: String((e as Error).message ?? e) });
    }
  };

  const models = picking ? modelRows(known, recent) : [];
  const extra = canFollow ? 1 : 0;
  return (
    <div className="settings-field">
      {label}
      {before ? (
        <span className="settings-typing">
          {from.length > 1 && (
            <select aria-label={`Provider of the ${label.toLowerCase()}`} value={value?.provider ?? ""} onChange={(e) => onChange({ provider: e.target.value, id: value?.id ?? "" })}>
              {from.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          )}
          <input autoFocus aria-label={label} value={value?.id ?? ""} placeholder="Model name" spellCheck={false} onChange={(e) => onChange({ provider: value?.provider ?? "", id: e.target.value })} />
          <button
            type="button"
            title="Back to the list"
            onClick={() => {
              if (!value?.id.trim()) onChange(before.value);
              setBefore(null);
            }}
          >
            ×
          </button>
        </span>
      ) : (
        <span className="settings-typing">
          <button type="button" className="settings-pick" aria-label={label} disabled={from.length === 0} onClick={() => setPicking(true)}>
            {value === null ? SAME_ROW.text : value.id ? modelName(known, value) : "Choose…"}
          </button>
          <button
            type="button"
            title="Type a name that is not in the list"
            disabled={from.length === 0}
            onClick={() => {
              setBefore({ value });
              onChange({ provider: from.find((p) => p.id === value?.provider)?.id ?? from[0].id, id: "" });
            }}
          >
            Other…
          </button>
        </span>
      )}
      {value?.id.trim() && (
        <span className="settings-about">
          <span>{aboutModel(known, value)}</span>
          <button type="button" className="guide-link" disabled={about?.result === null} title="Asks the model for one word" onClick={() => void check(value)}>
            {about?.result === null ? "Checking…" : "Check"}
          </button>
        </span>
      )}
      <span role="status" className={about?.result?.ok ? "settings-ok" : "settings-bad"}>
        {about?.result && `${about.result.ok ? "✓ " : ""}${about.result.text}`}
      </span>
      {about?.result?.command && <code className="settings-command">{about.result.command}</code>}
      {picking &&
        createPortal(
          <PickPopup
            title={label}
            rows={canFollow ? [SAME_ROW, ...models] : models}
            hint="Type a part of the name or the provider, e.g. opus"
            onPick={(i) => {
              const picked = i < extra ? null : models[i - extra].model;
              onChange(picked);
              setPicking(false);
              // Whether it can read the code at all is better known before it is asked.
              if (picked && known.find((p) => p.id === picked.provider)?.triesTools) void check(picked);
            }}
            onClose={() => setPicking(false)}
          />,
          document.body,
        )}
    </div>
  );
}
