import { useCallback, useEffect, useState } from "react";
import { createPortal } from "react-dom";
import type { Api } from "../api";
import { PickPopup } from "../nav/PickPopup";
import type { ProviderInfo, ReviewSettings, SettingsInfo } from "../types";
import { SAME, changed, differs, draftOf, languageName, payload, providerAdvice } from "./settings";

/** Provider, model and languages of this review, with an option to keep them for all. */
export function SettingsPanel({ api, onSaved }: { api: Api; onSaved: () => void }) {
  const [info, setInfo] = useState<SettingsInfo | null>(null);
  const [draft, setDraft] = useState<ReviewSettings | null>(null);
  const [providers, setProviders] = useState<ProviderInfo[] | null>(null);
  const [makeDefault, setMakeDefault] = useState(false);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const fail = (e: unknown) => setError(String((e as Error).message ?? e));

  const accept = useCallback((s: SettingsInfo) => {
    setInfo(s);
    setDraft(draftOf(s));
  }, []);
  const check = useCallback(() => {
    setProviders(null);
    setError(null);
    api.providers().then(setProviders).catch(fail);
  }, [api]);
  const load = useCallback(() => {
    check();
    api
      .settings()
      .then((s) => {
        accept(s);
        setMakeDefault(!s.defaults.model); // the first choice is usually meant for every review
      })
      .catch(fail);
  }, [api, accept, check]);
  useEffect(load, [load]);

  if (!info || !draft) return (
      <div className="settings">
        {error ? (
          <>
            <div className="comment-err">{error}</div>
            <div>
              <button onClick={load}>Try again</button>
            </div>
          </>
        ) : (
          "Loading settings…"
        )}
      </div>
    );

  const provider = providers?.find((p) => p.id === (draft.provider || providers[0]?.id));
  const advice = provider && providerAdvice(provider);
  const modelHint = provider?.models[0] ? `Model name, e.g. ${provider.models[0].id}` : "Model name";
  const allowRetention = async (allow: boolean) => {
    if (!provider) return;
    setBusy(true);
    setError(null);
    try {
      await api.setRetention(provider.id, allow);
      setProviders(await api.providers()); // other models can be chosen now
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };
  const set = (change: Partial<ReviewSettings>) => {
    setDraft({ ...draft, ...change });
    setSaved(false);
  };
  const dirty = changed(draft, info) || (makeDefault && differs(draft, info.defaults));
  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      accept(await api.setSettings(payload({ ...draft, provider: draft.provider || (provider?.id ?? "") }, info, makeDefault)));
      setMakeDefault(false);
      setSaved(true);
      onSaved();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  return (
    <form
      className="settings"
      onSubmit={(e) => {
        e.preventDefault();
        if (dirty && !busy) void save();
      }}
    >
      <div className="settings-status" role="status">
        {!providers && !error && "Checking the provider…"}
        {provider && !advice && (
          <span className="settings-ok">
            ✓ {provider.name} is ready <span className="ctx-dim">{`${provider.status.program} ${provider.status.version}`.trim()}</span>
          </span>
        )}
        {advice && (
          <>
            <div>{advice.text}</div>
            {advice.command && <code className="settings-command">{advice.command}</code>}
            <button type="button" onClick={check}>
              Check again
            </button>
          </>
        )}
      </div>

      {providers && providers.length > 1 && (
        <label>
          Provider
          <select value={draft.provider} onChange={(e) => set({ provider: e.target.value, model: "", fastModel: SAME })}>
            {providers.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {provider?.allowRetention !== undefined && !advice && (
        <label className="settings-check" title="Your code goes only to services that promise not to keep it. Fewer models can be chosen. This applies to every review.">
          <input type="checkbox" checked={!provider.allowRetention} disabled={busy} onChange={(e) => void allowRetention(!e.target.checked)} /> Only services that keep no data
        </label>
      )}
      {provider?.modelsError && !advice && (
        <div className="settings-note">
          The list of models could not be loaded: {provider.modelsError}. You can type a name under Other…{" "}
          <button type="button" onClick={check}>
            Try again
          </button>
        </div>
      )}
      <Choice
        label="Model for the overview: thorough"
        value={draft.model}
        options={provider?.models.map((m) => m.id) ?? []}
        name={(id) => provider?.models.find((m) => m.id === id)?.name ?? id}
        hint={modelHint}
        onChange={(model) => set({ model })}
      />
      <Choice
        label="Model for explanations and questions: fast"
        value={draft.fastModel}
        options={[SAME, ...(provider?.models.map((m) => m.id) ?? [])]}
        name={(id) => (id === SAME ? "The same as above" : (provider?.models.find((m) => m.id === id)?.name ?? id))}
        hint={modelHint}
        onChange={(fastModel) => set({ fastModel })}
      />
      <Choice label="Explanations in" value={draft.explainLanguage} options={info.languages} name={languageName} hint="Language tag, e.g. pt-BR" onChange={(explainLanguage) => set({ explainLanguage })} />
      <Choice label="Report in" value={draft.reportLanguage} options={info.languages} name={languageName} hint="Language tag, e.g. pt-BR" onChange={(reportLanguage) => set({ reportLanguage })} />
      <label className="settings-check">
        <input type="checkbox" checked={makeDefault} onChange={(e) => setMakeDefault(e.target.checked)} /> Use for new reviews
      </label>
      <div className="settings-actions">
        <button type="submit" disabled={!dirty || busy}>
          Save
        </button>
        {saved && !dirty && <span className="settings-ok">✓ Saved</span>}
      </div>
      {error && <div className="comment-err">{error}</div>}
    </form>
  );
}

const LONG = 15; // a longer list needs a search

const OTHER = "\u0000other";

/** A list with an "Other…" entry that turns into a text field. */
function Choice({ label, value, options, name = (o) => o, hint, onChange }: {
  label: string;
  value: string;
  options: string[];
  name?: (option: string) => string;
  hint: string;
  onChange: (v: string) => void;
}) {
  const [typing, setTyping] = useState(false);
  const [picking, setPicking] = useState(false);
  if (typing)
    return (
      <label>
        {label}
        <span className="settings-typing">
          <input autoFocus value={value} placeholder={hint} spellCheck={false} onChange={(e) => onChange(e.target.value)} />
          <button type="button" title="Back to the list" onClick={() => setTyping(false)}>
            ×
          </button>
        </span>
      </label>
    );
  const all = value && !options.includes(value) ? [...options, value] : options;
  if (options.length > LONG)
    return (
      <div className="settings-field">
        {label}
        <span className="settings-typing">
          <button type="button" className="settings-pick" aria-label={label} onClick={() => setPicking(true)}>
            {value ? name(value) : "Choose…"}
          </button>
          <button type="button" title="Type a name that is not in the list" onClick={() => (onChange(""), setTyping(true))}>
            Other…
          </button>
        </span>
        {picking &&
          createPortal(
            <PickPopup
              title={label}
              rows={all.map((o) => ({ text: name(o), place: o === SAME || name(o) === o ? "" : o }))}
              hint="Type a part of the name, e.g. opus"
              onPick={(i) => {
                onChange(all[i]);
                setPicking(false);
              }}
              onClose={() => setPicking(false)}
            />,
            document.body,
          )}
      </div>
    );
  return (
    <label>
      {label}
      <select value={value} onChange={(e) => (e.target.value === OTHER ? (onChange(""), setTyping(true)) : onChange(e.target.value))}>
        {!value && <option value="">Choose…</option>}
        {all.map((o) => (
          <option key={o} value={o}>
            {name(o)}
          </option>
        ))}
        <option value={OTHER}>Other…</option>
      </select>
    </label>
  );
}
