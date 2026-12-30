import { useCallback, useEffect, useState } from "react";
import type { Api } from "../api";
import type { ModelRef, ProviderInfo, ReviewSettings, SettingsInfo } from "../types";
import { Languages } from "./Languages";
import { ModelChoice } from "./ModelChoice";
import { ProviderList } from "./ProviderList";
import { SAME, atDefault, changed, complete, differs, draftOf, languageName, payload } from "./settings";

/** Providers, models and languages of this review, with an option to keep them for all. */
export function SettingsPanel({ api, toLanguages, onSaved }: { api: Api; /** Begin at the programming languages. */ toLanguages?: boolean; onSaved: () => void }) {
  const [info, setInfo] = useState<SettingsInfo | null>(null);
  const [draft, setDraft] = useState<ReviewSettings | null>(null);
  const [providers, setProviders] = useState<ProviderInfo[] | null>(null);
  const [checking, setChecking] = useState(false);
  const [makeDefault, setMakeDefault] = useState(false);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const fail = (e: unknown) => setError(String((e as Error).message ?? e));

  const accept = useCallback((s: SettingsInfo) => {
    setInfo(s);
    setDraft(draftOf(s));
  }, []);
  const check = useCallback((refresh: boolean) => {
    setChecking(true);
    setError(null);
    api.providers(refresh).then(setProviders).catch(fail).finally(() => setChecking(false));
  }, [api]);
  const load = useCallback(() => {
    check(false);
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

  const allowRetention = async (provider: string, allow: boolean) => {
    setBusy(true);
    setError(null);
    try {
      await api.setRetention(provider, allow);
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
  const usual = atDefault(draft, info);
  const savable = complete(draft, info) && (changed(draft, info) || (makeDefault && differs(draft, info.defaults)));
  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      accept(await api.setSettings(payload(draft, info, makeDefault && !usual)));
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
        if (savable && !busy) void save();
      }}
    >
      <ProviderList providers={providers} checking={checking} busy={busy} onCheck={() => check(true)} onRetention={(p, allow) => void allowRetention(p, allow)} />
      <ModelChoice
        api={api}
        label="Model for the overview: thorough"
        value={{ provider: draft.provider, id: draft.model }}
        providers={providers}
        recent={info.recent}
        onChange={(m) => set({ provider: m?.provider ?? "", model: m?.id ?? "" })}
      />
      <ModelChoice
        api={api}
        label="Model for explanations and questions: fast"
        value={draft.fastModel === SAME ? null : { provider: draft.fastProvider, id: draft.fastModel }}
        canFollow
        providers={providers}
        recent={info.recent}
        onChange={(m: ModelRef | null) => set({ fastProvider: m?.provider ?? "", fastModel: m ? m.id : SAME })}
      />
      <Choice label="Explanations in" value={draft.explainLanguage} options={info.languages} name={languageName} hint="Language tag, e.g. pt-BR" onChange={(explainLanguage) => set({ explainLanguage })} />
      <Choice label="Report in" value={draft.reportLanguage} options={info.languages} name={languageName} hint="Language tag, e.g. pt-BR" onChange={(reportLanguage) => set({ reportLanguage })} />
      <label className="settings-check" title={usual ? "New reviews use these settings already" : undefined}>
        <input type="checkbox" checked={usual || makeDefault} disabled={usual} onChange={(e) => setMakeDefault(e.target.checked)} /> Use for new reviews
      </label>
      <div className="settings-actions">
        <button type="submit" disabled={!savable || busy}>
          Save
        </button>
        {saved && !savable && <span className="settings-ok">✓ Saved</span>}
      </div>
      {error && <div className="comment-err">{error}</div>}
      <Languages
        api={api}
        inView={toLanguages}
        onInstalled={async () => {
          await api.reopen();
          window.location.reload();
        }}
      />
    </form>
  );
}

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
