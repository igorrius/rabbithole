import { useEffect, useMemo, useRef, useState } from "react";
import type { Api } from "../api";
import type { ModuleInfo } from "../types";
import { arrange, isOn, offList, pendingCount, toggle, type Filter } from "./moduleList";

const FEW = 8;

interface Props {
  api: Api;
  /** The module to show first. */
  initial?: string;
  onOpen: (path: string, line: number, label: string) => void;
  onClose: () => void;
  /** Analyzes the code again; the page is loaded anew afterwards. Resolves with a problem, if there is one. */
  onUpdate: () => Promise<string>;
}

/** What finds entry points: easy to find, understand, and turn on or off. */
export function ModulesWindow({ api, initial, onOpen, onClose, onUpdate }: Props) {
  const [all, setAll] = useState<ModuleInfo[] | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [picked, setPicked] = useState(initial ?? "");
  const [changes, setChanges] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const search = useRef<HTMLInputElement>(null);

  useEffect(() => {
    api.modules().then(setAll, (e) => setProblem(String(e.message ?? e)));
    search.current?.focus();
  }, [api]);

  const { used, rest } = useMemo(() => arrange(all ?? [], query, filter, changes), [all, query, filter, changes]);
  const shown = [...used, ...rest];
  const current = shown.find((m) => m.id === picked) ?? shown[0];
  const pending = pendingCount(all ?? [], changes);

  const update = async () => {
    if (!all) return;
    setBusy(true);
    setProblem("");
    try {
      await api.setModules(offList(all, changes));
      setProblem(await onUpdate());
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
    setBusy(false);
  };
  // Switches do what they say, also if the window is just closed.
  const close = () => {
    if (busy) return;
    if (pending > 0) void update();
    else onClose();
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    e.stopPropagation();
    const i = shown.findIndex((m) => m.id === current?.id);
    if (e.key === "Escape") close();
    else if (e.key === "ArrowDown") setPicked(shown[Math.min(i + 1, shown.length - 1)]?.id ?? "");
    else if (e.key === "ArrowUp") setPicked(shown[Math.max(i - 1, 0)]?.id ?? "");
    else return;
    e.preventDefault();
  };
  const row = (m: ModuleInfo) => {
    const on = isOn(m, changes);
    return (
      <div key={m.id} className={`module-row${m.id === current?.id ? " sel" : ""}${on ? "" : " off"}`} onClick={() => setPicked(m.id)}>
        <input type="checkbox" role="switch" className="switch" checked={on} disabled={busy} aria-label={`${m.name}: ${on ? "on" : "off"}`} onClick={(e) => e.stopPropagation()} onChange={() => setChanges(toggle(changes, m))} />
        <span className="route-kind">{m.tag}</span>
        <span className="module-name">
          <b>{m.name}</b>
          <span className="ctx-dim">{m.description}</span>
        </span>
        <span className="ctx-dim">{!on ? "off" : m.total > 0 ? `${m.total} found` : ""}</span>
      </div>
    );
  };
  const count = (f: Filter) => (all ?? []).filter((m) => f === "all" || isOn(m, changes) === (f === "on")).length;

  return (
    <div className="qo-backdrop" onMouseDown={close}>
      <div className="modules" role="dialog" aria-label="Entry point modules" onMouseDown={(e) => e.stopPropagation()} onKeyDown={onKeyDown}>
        <div className="modules-head">
          <b>Entry point modules</b>
          <input ref={search} value={query} placeholder="Search by name, library or what it finds: kafka, sarama, /orders…" onChange={(e) => setQuery(e.target.value)} />
          {(["all", "on", "off"] as const).map((f) => (
            <button key={f} aria-pressed={filter === f} onClick={() => setFilter(f)}>
              {{ all: "All", on: "On", off: "Off" }[f]} {count(f)}
            </button>
          ))}
        </div>
        <div className="modules-body">
          <div className="modules-list">
            {used.length > 0 && <div className="panel-title">Used in this review</div>}
            {used.map(row)}
            {rest.length > 0 && <div className="panel-title">Nothing in this review</div>}
            {rest.map(row)}
            {all && shown.length === 0 && <div className="empty">No module fits. Turn off the filter or search for something else.</div>}
            {!all && !problem && <div className="empty">Loading…</div>}
          </div>
          {current && <Detail key={current.id} m={current} on={isOn(current, changes)} onOpen={onOpen} />}
        </div>
        {(pending > 0 || problem || busy) && (
          <div className="modules-foot" role="status">
            <span>{busy ? "Analyzing the code again…" : problem || `${pending} ${pending === 1 ? "change" : "changes"}. Updating the routes takes a few seconds.`}</span>
            {problem && !busy && <button onClick={onClose}>Close</button>}
            <button disabled={busy || Object.keys(changes).length === 0} onClick={() => setChanges({})}>
              Undo
            </button>
            <button disabled={busy || pending === 0} onClick={() => void update()}>
              Update routes
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

function Detail({ m, on, onOpen }: { m: ModuleInfo; on: boolean; onOpen: Props["onOpen"] }) {
  const [more, setMore] = useState(false);
  const found = more ? m.found : m.found.slice(0, FEW);
  const place = (e: ModuleInfo["found"][number], i: number) => (
    <button key={i} className="module-found" onClick={() => onOpen(e.site.path, e.site.line, e.label)}>
      <span>{e.label}</span>
      <span className="ctx-dim">{`${e.site.path}:${e.site.line}`}</span>
    </button>
  );
  return (
    <div className="module-detail">
      <h3>{m.name}</h3>
      <div className="ctx-dim">Comes with rabbithole{on ? "" : " · off"}</div>
      <p>{m.description}</p>
      <div className="panel-title">Found in this review · {m.total}</div>
      {found.map(place)}
      {m.found.length > found.length && (
        <button className="guide-link" onClick={() => setMore(true)}>
          Show {m.found.length - found.length} more
        </button>
      )}
      {m.total === 0 && <div className="ctx-dim">{m.used ? "Nothing in this code." : "It was off when this code was analyzed."}</div>}
      {m.unseen.length > 0 && (
        <>
          <div className="panel-title">Handler not visible · {m.unseen.length}</div>
          <div className="ctx-dim">The library is called here, but what handles the calls is passed in from elsewhere.</div>
          {m.unseen.map(place)}
        </>
      )}
      <div className="panel-title">Looks for</div>
      {m.looksFor.map((l) => (
        <div key={l} className="module-looks">
          {l}
        </div>
      ))}
    </div>
  );
}
