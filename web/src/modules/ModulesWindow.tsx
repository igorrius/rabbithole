import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Api } from "../api";
import type { ModuleDraft, ModuleInfo } from "../types";
import { DraftCard } from "./DraftCard";
import { FoundList } from "./FoundList";
import { arrange, countOf, families, isOn, offList, pendingCount, toggle, type Filter } from "./moduleList";

interface Props {
  api: Api;
  /** The module to show first. */
  initial?: string;
  onOpen: (path: string, line: number, label: string) => void;
  onClose: () => void;
  /** Lets the guide write or change a module; absent if it cannot. */
  onWrite?: (m?: ModuleInfo) => void;
  /** Drafts were accepted or discarded. */
  onDrafts: () => void;
  /** Analyzes the code again; the page is loaded anew afterwards and shows this module. Resolves with a problem, if there is one. */
  onUpdate: (show: string) => Promise<string>;
}

/** What finds entry points: easy to find, understand, and turn on or off. */
export function ModulesWindow({ api, initial, onOpen, onClose, onWrite, onDrafts, onUpdate }: Props) {
  const [all, setAll] = useState<ModuleInfo[] | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [picked, setPicked] = useState(initial ?? "");
  const [changes, setChanges] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [deleted, setDeleted] = useState(0);
  /** The module whose code is edited; "" is a new one. */
  const [editing, setEditing] = useState<string | null>(null);
  const search = useRef<HTMLInputElement>(null);
  const first = useRef(!initial); // what waits for a decision is shown first

  const [drafts, setDrafts] = useState<ModuleDraft[]>([]);
  const [draft, setDraft] = useState("");

  const load = useCallback(async () => {
    await api.modules().then(setAll, (e) => setProblem(String(e.message ?? e)));
    await api.drafts().then(
      (l) => {
        setDrafts(l);
        setDraft((d) => (l.some((x) => x.id === d) ? d : ""));
        if (first.current && l.length > 0) setDraft(l[0].id);
        first.current = false;
      },
      () => {},
    );
  }, [api]);
  useEffect(() => {
    void load();
    search.current?.focus();
  }, [load]);

  const { used, rest } = useMemo(() => arrange(all ?? [], query, filter, changes), [all, query, filter, changes]);
  const shown = [...used, ...rest];
  const current = shown.find((m) => m.id === picked) ?? shown[0];
  const pending = pendingCount(all ?? [], changes) + deleted;
  /** Does something with a module of the user and reads the list again. */
  const act = async (what: Promise<{ id: string }>) => {
    setProblem("");
    try {
      const { id } = await what;
      await load();
      setPicked(id);
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
  };

  const update = async (show = "") => {
    if (!all) return;
    setBusy(true);
    setProblem("");
    try {
      await api.setModules(offList(all, changes));
      setProblem(await onUpdate(show));
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
    setBusy(false);
  };
  // Switches do what they say, also if the window is just closed.
  const close = () => {
    if (busy) return;
    if (pending > 0) void update(picked);
    else onClose();
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    e.stopPropagation();
    const i = shown.findIndex((m) => m.id === current?.id);
    if (editing !== null) return;
    if (e.key === "Escape") close();
    else if (e.key === "ArrowDown") setPicked(shown[Math.min(i + 1, shown.length - 1)]?.id ?? "");
    else if (e.key === "ArrowUp") setPicked(shown[Math.max(i - 1, 0)]?.id ?? "");
    else return;
    e.preventDefault();
  };
  const open = drafts.find((d) => d.id === draft);
  /** One click: the module is kept, turned on, and the routes are updated. */
  const accept = async (id: string) => {
    setBusy(true);
    setProblem("");
    try {
      const added = await api.acceptDraft(id);
      onDrafts();
      await update(added.id);
      await load(); // only if the page stays
    } catch (e) {
      setProblem(String((e as Error).message ?? e));
    }
    setBusy(false);
  };
  const row = (m: ModuleInfo) => {
    const on = isOn(m, changes);
    return (
      <div key={m.id} className={`module-row${m.id === current?.id && !open ? " sel" : ""}${on ? "" : " off"}`} onClick={() => (setPicked(m.id), setDraft(""))}>
        <input type="checkbox" role="switch" className="switch" checked={on && !m.own?.problem} disabled={busy || !!m.own?.problem} aria-label={`${m.name}: ${on ? "on" : "off"}`} onClick={(e) => e.stopPropagation()} onChange={() => setChanges(toggle(changes, m))} />
        <span className="route-kind">{m.tag}</span>
        <span className="module-name">
          <span>
            <b>{m.name}</b>
          </span>
          <span className="ctx-dim">{m.own ? `${m.own.by === "you" ? "Added by you" : `Written by ${m.own.by}`} · ${m.description}` : `Built in · ${m.description}`}</span>
        </span>
        <span className="ctx-dim">{m.own?.problem || m.failed ? "problem" : !on ? "off" : m.total > 0 ? `${m.total} found` : ""}</span>
      </div>
    );
  };

  const group = (list: ModuleInfo[]) =>
    families(list).map((f) =>
      f.modules.length === 1 ? (
        row(f.modules[0])
      ) : (
        <div key={f.tag} className="module-family">
          <div className="module-family-head" title="One knows the library itself, others how your code wraps it. What both find is shown once.">
            <span className="route-kind">{f.tag}</span> {f.modules.length} modules work together
          </div>
          {f.modules.map(row)}
        </div>
      ),
    );

  return (
    <div className="qo-backdrop" onMouseDown={close}>
      <div className="modules" role="dialog" aria-label="Entry point modules" onMouseDown={(e) => e.stopPropagation()} onKeyDown={onKeyDown}>
        <div className="modules-head">
          <b>Entry point modules</b>
          <input ref={search} value={query} placeholder="Search by name, library or what it finds: kafka, sarama, /orders…" onChange={(e) => setQuery(e.target.value)} />
          {(["all", "on", "off", "own"] as const).map((f) => (
            <button key={f} aria-pressed={filter === f} onClick={() => setFilter(f)}>
              {{ all: "All", on: "On", off: "Off", own: "Yours" }[f]} {countOf(all ?? [], f, changes)}
            </button>
          ))}
          <button className="primary" disabled={!onWrite} onClick={() => onWrite?.()} title={onWrite ? "Say which library or wrapper it is about. The guide writes the module and tries it on this code; you decide." : "Set up the guide first: it writes modules"}>
            Write with the guide
          </button>
        </div>
        <div className="modules-about">A module tells rabbithole where a library starts your code: an HTTP handler, a Kafka consumer, a job. What it finds becomes a route when this change is reached from it.</div>
        <div className="modules-body">
          <div className="modules-list">
            {drafts.length > 0 && (
              <div className="module-drafts">
                <b>{drafts.length === 1 ? "1 draft is waiting for you" : `${drafts.length} drafts are waiting for you`}</b>
                {drafts.map((d) => (
                  <button key={d.id} aria-pressed={d.id === draft} onClick={() => setDraft(d.id)}>
                    {d.found.info.name}: finds {d.found.total} {d.found.total === 1 ? "place" : "places"}
                  </button>
                ))}
              </div>
            )}
            {used.length > 0 && <div className="panel-title">Used in this review</div>}
            {group(used)}
            {rest.length > 0 && <div className="panel-title">Nothing in this review</div>}
            {group(rest)}
            {all && shown.length === 0 && <div className="empty">No module fits. Turn off the filter or search for something else.</div>}
            {!all && !problem && <div className="empty">Loading…</div>}
            <button className="guide-small modules-code" onClick={() => setEditing("")}>
              Add a module from code…
            </button>
          </div>
          {editing !== null ? (
            <Editor
              key={editing}
              api={api}
              code={all?.find((m) => m.id === editing)?.own?.code}
              onCancel={() => setEditing(null)}
              onSave={async (code) => {
                const { id } = await (editing ? api.changeModule(editing, code) : api.addModule(code));
                await load();
                setPicked(id);
                setEditing(null);
              }}
            />
          ) : open ? (
            <DraftCard
              key={open.id}
              d={open}
              busy={busy}
              onOpen={onOpen}
              onAccept={() => void accept(open.id)}
              onDiscard={() => void api.discardDraft(open.id).then(load, (e) => setProblem(String(e.message ?? e))).then(onDrafts)}
            />
          ) : (
            current && (
              <Detail
                key={current.id}
                m={current}
                on={isOn(current, changes)}
                onOpen={onOpen}
                onWrite={onWrite && (() => onWrite(current))}
                onEdit={() => setEditing(current.id)}
                onRestore={() => void act(api.restoreModule(current.id))}
                onDelete={() => void act(api.deleteModule(current.id)).then(() => current.used && setDeleted((n) => n + 1))}
              />
            )
          )}
        </div>
        {(pending > 0 || problem || busy) && (
          <div className="modules-foot" role="status">
            <span>{busy ? "Analyzing the code again…" : problem || `${pending} ${pending === 1 ? "change" : "changes"}. Updating the routes takes a few seconds.`}</span>
            {problem && !busy && <button onClick={onClose}>Close</button>}
            <button disabled={busy || Object.keys(changes).length === 0} onClick={() => setChanges({})}>
              Undo
            </button>
            <button disabled={busy || pending === 0} onClick={() => void update(picked)}>
              Update routes
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

/** The code of a module. It is checked when saved, and runs only in a sandbox. */
function Editor({ api, code, onSave, onCancel }: { api: Api; code?: string; onSave: (code: string) => Promise<void>; onCancel: () => void }) {
  const [text, setText] = useState(code ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      await onSave(text);
    } catch (e) {
      setError(String((e as Error).message ?? e));
      setBusy(false);
    }
  };
  return (
    <div className="module-detail module-editor">
      <div className="comment-actions">
        <input type="file" accept=".js,.mjs,text/javascript" aria-label="Read the code from a file" onChange={(e) => void e.target.files?.[0]?.text().then(setText)} />
        {!text && <button onClick={() => void api.moduleExample().then((x) => setText(x.code))}>Start from an example</button>}
      </div>
      <textarea value={text} spellCheck={false} placeholder="JavaScript with the functions info, interests and detect" onChange={(e) => setText(e.target.value)} onKeyDown={(e) => e.key === "Escape" && onCancel()} />
      {error && <div className="comment-err">{error}</div>}
      <div className="comment-actions">
        <button onClick={() => void save()} disabled={busy || !text.trim()}>
          Save
        </button>
        <button onClick={onCancel}>Cancel</button>
      </div>
    </div>
  );
}

interface DetailProps {
  m: ModuleInfo;
  on: boolean;
  onOpen: Props["onOpen"];
  onWrite?: () => void;
  onEdit: () => void;
  onRestore: () => void;
  onDelete: () => void;
}

function Detail({ m, on, onOpen, onWrite, onEdit, onRestore, onDelete }: DetailProps) {
  const [showCode, setShowCode] = useState(false);
  const [sure, setSure] = useState(false);
  const place = (e: ModuleInfo["unseen"][number], i: number) => (
    <button key={i} className="module-found" onClick={() => onOpen(e.site.path, e.site.line, e.label)}>
      <span>{e.label}</span>
      <span className="ctx-dim">{`${e.site.path}:${e.site.line}`}</span>
    </button>
  );
  return (
    <div className="module-detail">
      <h3>{m.name}</h3>
      <div className="ctx-dim">
        {m.own ? `${m.own.by === "you" ? "Added by you" : `Written by ${m.own.by}`} · ${new Date(m.own.changedAt).toLocaleDateString()} · version ${m.own.version}` : "Comes with rabbithole"}
        {on ? "" : " · off"}
      </div>
      <p>{m.description}</p>
      {m.failed && <div className="guide-problem">It did not finish in this review and found nothing: {m.failed}</div>}
      <FoundList found={m.found} total={m.total} leads={m.leads} onOpen={onOpen} />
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
      {m.own && (
        <>
          <div className="panel-title">Can do</div>
          <div>Only point at places in the code. No files, no network.</div>
          <div className="comment-actions module-actions">
            <button onClick={() => setShowCode(!showCode)}>{showCode ? "Hide code" : "Show code"}</button>
            {onWrite && <button onClick={onWrite}>Ask the guide to change it</button>}
            <button onClick={onEdit}>Change the code</button>
            {m.own.previous && <button onClick={onRestore}>Back to the previous version</button>}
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
          {showCode && <pre className="module-code">{m.own.code}</pre>}
        </>
      )}
    </div>
  );
}
