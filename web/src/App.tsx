import { useCallback, useEffect, useMemo, useReducer, useRef, useState, useSyncExternalStore } from "react";
import type { EditorView } from "@codemirror/view";
import { hasLinks, isCode, noLinks, setAnalyzed, setLanguages } from "./languages";
import { ApiError, createApi, takeToken } from "./api";
import type { Behavior, BehaviorRoute, Block, CodeSymbol, Comment, Definition, FileContext, FileSummary, Hint, Implementations, Input, Marker, Review, RouteTree as Tree, Side, Usages } from "./types";
import { FileTree } from "./files/FileTree";
import { fileMark, nextToReview, toggleFile } from "./files/reviewed";
import { isLibrary, shownPath } from "./nav/library";
import { arrive, beside, keep, noTabs, passing, shut, use } from "./files/tabs";
import { ViewModes } from "./files/ViewModes";
import { onlyOneView, useFiles } from "./files/useFiles";
import { type DiffViewProps, DiffView, type CursorTarget, type Reveal } from "./diff/DiffView";
import { navReducer, type Frame } from "./nav/nav";
import { isFor, restorePlace, type Opened, type Place } from "./nav/place";
import { canOpen, baseName, symbolFrame, symbolPlace, symbolLabel } from "./nav/symbols";
import { Breadcrumb } from "./nav/Breadcrumb";
import { SymbolHint, type Explained, type HintAt } from "./nav/SymbolHint";
import { UsagesPopup } from "./nav/UsagesPopup";
import { comparedText } from "./start/compared";
import { NothingYet } from "./start/NothingYet";
import { framesTo, panelMessage } from "./routes/routeState";
import { RouteTree } from "./routes/RouteTree";
import { AnalysisStatus } from "./nav/AnalysisStatus";
import { useAnalysis } from "./nav/useAnalysis";
import { Layout } from "./layout/Layout";
import { useEditorComments, writingOnDeleted, type CommentHandlers } from "./comments/editorComments";
import { useEditorContext, type ContextHandlers, type NameCommand } from "./context/editorContext";
import { metaIndexFor } from "./comments/anchor";
import { onDrafts, restoreDrafts, unsaved } from "./comments/drafts";
import { CommentsPanel } from "./comments/CommentsPanel";
import { DiscussionsList } from "./discussions/DiscussionsList";
import { inCode } from "./discussions/discussions";
import { useDiscussions } from "./discussions/useDiscussions";
import { toConfirm } from "./comments/checks";
import { useCheck } from "./comments/useCheck";
import { dismissed, toDo, withClicks, type Done } from "./guide/finished";
import { ReportTab } from "./report/ReportTab";
import { SendWindow } from "./send/SendWindow";
import { QuickOpen } from "./quickopen/QuickOpen";
import { KeyHelp } from "./KeyHelp";
import { createNames, type CodeLinks } from "./guide/names";
import { PickBar, type Picked } from "./pick/PickBar";
import type { OnPick } from "./pick/fragment";
import { PickPopup } from "./nav/PickPopup";
import { keepModule, takeModule } from "./modules/after";
import { ModulesWindow } from "./modules/ModulesWindow";
import { Composer } from "./guide/Composer";
import { RulesWindow } from "./rules/RulesWindow";
import { InputPanel } from "./input/InputPanel";
import { countValues } from "./input/input";
import { MarkersPanel } from "./markers/MarkersPanel";
import { kindName, notChecked, questionAbout } from "./markers/markers";
import { useMarkers } from "./markers/useMarkers";
import { forksOf, functionAt, mapOf, neverOpened, nextStep, type Fn } from "./forks/forks";
import { NextButton } from "./forks/NextButton";
import { NeverOpened } from "./forks/NeverOpened";
import { BehaviorPanel } from "./behavior/BehaviorPanel";
import { StartPanel } from "./start/StartPanel";
import { framesOf } from "./start/start";
import { useStart } from "./start/useStart";
import { useFlowMarks } from "./flow/editorFlow";
import { placesOf } from "./flow/flow";
import { FlowPanel } from "./flow/FlowPanel";
import { NewsBar } from "./live/NewsBar";
import { UpdateBar } from "./live/UpdateBar";
import { releaseNotes } from "./live/updateText";
import { onUnsent, restoreUnsent, unsent } from "./guide/unsent";
import { GuidePanel, type GuideCommands } from "./guide/GuidePanel";
import { bridge } from "./editor";
import { useGlobalKeys } from "./keymap";
import { keyLabel, keysOf, type CommandId } from "./keys";

const api = createApi(takeToken());
const resolveNames = createNames(api.names);

function ReviewedButton({ file, reviewed, onClick }: { file: FileSummary; reviewed: Record<string, boolean>; onClick: () => void }) {
  const { state, text } = fileMark(file.hunks, reviewed);
  return (
    <button className={`file-reviewed ${state}`} onClick={onClick} title={`${state === "done" ? "Unmark the whole file" : "Mark the whole file and open the next one"} (${keysOf("fileReviewed")}); ${keysOf("reviewed")} marks one change`}>
      {state === "done" ? "✓ File reviewed" : <>Mark <span className="reviewed-word">file </span>reviewed{state === "part" && ` (${text})`}</>}
    </button>
  );
}

/** Library code has nothing to comment on and no way to the change. */
const PLAIN: DiffViewProps["extensions"] = [];

/** Quiet, but there when it is needed for a bug report or after an update. */
function Version({ v, onCheck }: { v: string; onCheck: () => void }) {
  if (!v.startsWith("v")) return <span className="version">{v}</span>; // built from source
  return (
    <>
      <a className="version" href={releaseNotes(v)} target="_blank" rel="noreferrer" title="What's new in this version">
        {v}
      </a>
      <button className="version-check" onClick={onCheck} title="Check for a newer version now" aria-label="Check for a newer version">
        ↻
      </button>
    </>
  );
}

/** Whether there is an unfinished question or description for the guide that is not kept with the place. */
const writingToGuide = () => [...document.querySelectorAll<HTMLTextAreaElement>(".guide-ask:not([data-kept]) textarea")].some((t) => t.value.trim());

type Notice = { text: string; x: number; y: number };

export function App() {
  const [review, setReview] = useState<Review | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tabs, setTabs] = useState(noTabs);
  /** Presses of the button that checks for a newer release. */
  const [updateChecks, setUpdateChecks] = useState(0);
  const [{ stack, future }, navigate] = useReducer(navReducer, { stack: [], future: [] });
  const [reviewed, setReviewed] = useState<Record<string, boolean>>({});
  const [comments, setComments] = useState<Comment[]>([]);
  const marks = useRef(reviewed); // ahead of the state right after a mark
  marks.current = reviewed;
  /** Whether all changes of a file are reviewed. */
  const isDone = useRef<(path: string) => boolean>(() => false);
  isDone.current = (path) => {
    const f = review?.files.find((f) => f.path === path);
    return !!f && fileMark(f.hunks, marks.current).state === "done";
  };
  const [overviewClosed, setOverviewClosed] = useState(false);
  const [bottom, setBottom] = useState<Place["bottom"]>("comments");
  const [asWritten, setAsWritten] = useState(false); // the report, instead of its translation
  const [reveal, setReveal] = useState<Reveal | null>(null);
  const [quickOpen, setQuickOpen] = useState(false);
  const routeSearch = useRef<HTMLInputElement>(null);
  const [wantedRoute, setWantedRoute] = useState<{ index: number } | null>(null);
  const [filesMode, setFilesMode] = useState<"changed" | "all">("changed");
  const [inTree, setInTree] = useState<{ path: string } | null>(null);
  const [located, setLocated] = useState(false);
  useEffect(() => {
    if (!inTree) return;
    setLocated(true);
    const t = setTimeout(() => setLocated(false), 1200);
    return () => clearTimeout(t);
  }, [inTree]);
  const [allFiles, setAllFiles] = useState<string[] | null>(null);
  useEffect(() => {
    // At once, so that Ctrl+P and Enter in one go find any file.
    api.files().then(setAllFiles).catch(() => setAllFiles([])); // the changed ones are still there
  }, []);
  const [help, setHelp] = useState(false);
  const [modules, setModules] = useState<{ at?: string } | null>(takeModule); // after an update of the routes: what it has brought
  const [drafts, setDrafts] = useState(0);
  const [rules, setRules] = useState(false);
  const [ruleDrafts, setRuleDrafts] = useState(0);
  const countDrafts = useCallback(() => {
    void api.drafts().then((l) => setDrafts(l.length), () => {});
    void api.rules().then((r) => setRuleDrafts(r.drafts.length), () => {});
  }, []);
  useEffect(countDrafts, [countDrafts]);
  /** What to ask the guide for when it is about a module. */
  const [sending, setSending] = useState<{ translated: boolean; only?: number } | null>(null);
  const [wish, setWish] = useState<{ title: string; module?: string; rule?: boolean } | null>(null);
  const editorCommands = useRef<((id: CommandId, byMouse?: boolean) => void) | null>(null);
  const [only, setOnly] = useState(false); // the file is squeezed to the highlighted name
  const underMouse = useRef<((what: NameCommand) => boolean) | null>(null);
  const [usages, setUsages] = useState<{ symbol: CodeSymbol; usages: Usages; from?: number } | null>(null);
  const [hint, setHint] = useState<(Explained & { at: HintAt; held: boolean }) | null>(null);
  const openBlocks = useRef(new Set<string>());
  const [notice, setNotice] = useState<Notice | null>(null);
  const [tree, setTree] = useState<Tree | null>(null);
  const [allHints, setAllHints] = useState<Hint[]>([]);
  const [oldDismissed, setOldDismissed] = useState<Set<string>>(new Set()); // up to v0.30
  const [clicks, setClicks] = useState<ReadonlyMap<string, Done>>(new Map());
  const judged = useMemo(() => withClicks(allHints, clicks), [allHints, clicks]);
  const hints = useMemo(() => toDo(judged), [judged]);
  const dismissedHints = useMemo(() => dismissed(judged), [judged]);
  const [contexts, setContexts] = useState<Record<string, FileContext>>({});
  const cursor = useRef({ line: 0, col: 1 });
  const visit = useRef(0); // changes with every jump: late answers belong to an earlier one

  const fail = useCallback((e: unknown) => setError(String((e as Error).message ?? e)), []);
  const active = stack[stack.length - 1]?.path ?? null;
  const activeNow = useRef(active);
  activeNow.current = active;
  const analysis = useAnalysis(api);
  setAnalyzed(analysis.languages ?? []);
  /** Files shown as they are now instead of as a diff; each on its own, so that no deletion is overlooked in the next one. */
  const [wholeFiles, setWholeFiles] = useState<ReadonlySet<string>>(new Set());
  const asDiff = useCallback((path: string) => setWholeFiles((w) => (w.has(path) ? new Set([...w].filter((p) => p !== path)) : w)), []);
  const files = useFiles(api, review, active, fail, analysis.state === "ready", !!active && wholeFiles.has(active));
  const { ensure } = files;
  const { all: allMarkers, open: markers, loaded: markersLoaded, finish: finishMarker, toggle: toggleMarkers, reload: reloadMarkers } = useMarkers(api, analysis.state !== "running", fail);
  const start = useStart(api, analysis.state === "ready", markers.length, fail);

  const [behavior, setBehavior] = useState<Behavior | null>(null);
  const [noBehavior, setNoBehavior] = useState("");
  useEffect(() => {
    if (analysis.state === "ready") api.behavior().then(setBehavior, (e) => setNoBehavior(`The two versions could not be compared: ${(e as Error).message ?? e}`));
  }, [analysis.state]);

  const [input, setInput] = useState<Input | null>(null);
  const [noInput, setNoInput] = useState("");
  useEffect(() => {
    if (analysis.state === "ready") api.input().then(setInput, (e) => setNoInput(`The ways of values could not be read: ${(e as Error).message ?? e}`));
  }, [analysis.state]);

  const reloadComments = useCallback(() => api.comments().then(setComments), []);
  const discussions = useDiscussions(api, useCallback(() => void reloadComments().catch(() => {}), [reloadComments]));
  const openTalks = discussions.list.filter((d) => !d.resolved).length;
  const openThere = useMemo(() => new Set([...discussions.ofComment].filter(([, d]) => d.resolvable && !d.resolved).map(([id]) => id)), [discussions.ofComment]);

  useEffect(() => {
    api
      .review()
      .then((r) => {
        setLanguages(r.languages);
        setReview(r);
      })
      .catch(fail);
    api.reviewed().then(setReviewed).catch(() => {});
    reloadComments().catch(() => {});
  }, [reloadComments, fail]);

  const settle = useCallback((c: Comment, settled: boolean) => void api.settleComment(c.id, settled).then(reloadComments).catch(fail), [reloadComments, fail]);

  const service = review?.service ?? "";
  const { ofComment, resolve: resolveTalk, reply: replyToTalk } = discussions;
  /** There first: what is refused there stays open here. Reading the answer then settles it here. */
  const resolveComment = useCallback(
    async (c: Comment) => {
      const d = ofComment.get(c.id);
      try {
        if (d) await resolveTalk(d, true);
        await api.settleComment(c.id, true);
        await reloadComments();
      } catch (e) {
        fail(e);
      }
    },
    [ofComment, resolveTalk, reloadComments, fail],
  );

  /** The note goes, or comes back, at once; the server remembers it for later commits. */
  const finishHint = useCallback(
    (h: Hint, done: Done) => {
      setClicks((c) => new Map(c).set(h.id, done));
      api.finishHint(h, done).catch((e) => {
        setClicks((c) => new Map(c).set(h.id, h.done ?? ""));
        fail(e);
      });
    },
    [fail],
  );
  useEffect(() => {
    const taken = allHints.filter((h) => oldDismissed.has(h.id));
    if (taken.length === 0) return;
    for (const h of taken) if (!h.done) finishHint(h, "dismissed");
    setOldDismissed((d) => new Set([...d].filter((id) => !taken.some((h) => h.id === id))));
  }, [allHints, oldDismissed, finishHint]);

  const ready = analysis.state === "ready";
  useEffect(() => {
    if (ready) api.routes().then(setTree).catch(fail);
  }, [ready, fail]);

  // Changed declarations are shown whole, with links to what surrounds them.
  useEffect(() => {
    if (!ready || !active || !isCode(active) || isLibrary(active) || contexts[active]) return;
    api
      .context(active)
      .then((c) => {
        setContexts((x) => ({ ...x, [active]: c }));
        ensure(active, { ranges: c.symbols.map((s) => ({ from: s.symbol.loc.startLine ?? s.symbol.loc.line, to: s.symbol.loc.endLine ?? s.symbol.loc.line })) });
      })
      .catch(fail);
  }, [ready, active, contexts, ensure, fail]);

  useEffect(() => {
    if (!notice) return;
    const t = setTimeout(() => setNotice(null), 4000);
    return () => clearTimeout(t);
  }, [notice]);

  /** Brings a place on screen, in a new tab beside the file on screen if asked; the stack is updated by the callers below. */
  /** Where the reader was in files that were left. */
  const spotIn = useRef(new Map<string, Reveal>());
  const onLeaveFile = useCallback((path: string, at: Reveal) => void spotIn.current.set(path, at), []);
  const show = useCallback(
    (f: Frame, r?: Reveal, newTab = false) => {
      const from = activeNow.current;
      setTabs((t) => arrive(newTab ? beside(t, from, f.path) : t, f.path, isDone.current));
      ensure(f.path, { ranges: f.range ? [f.range] : [] });
      if (r?.side === "old") asDiff(f.path); // only the diff has deleted lines
      visit.current++;
      cursor.current = { line: f.line, col: f.col ?? 1 };
      setReveal(r ?? (f.line > 0 ? { side: "new", line: f.line, col: f.col } : null));
      setUsages(null);
      setImplementations(null);
      setNotice(null);
      setHint(null);
      setFlow((f) => (f === "front" ? "behind" : f));
    },
    [ensure, asDiff],
  );

  // The guide follows the cursor once it rests.
  const guideCommands = useRef<GuideCommands | null>(null);

  // The piece of code picked with a click, a selection or a key.
  const [picked, setPicked] = useState<Picked | null>(null);
  const [usable, setUsable] = useState(true);
  /** The new text goes there in the language of the report, as with the others. */
  const updateThere = useCallback(
    async (c: Comment) => {
      try {
        let t = asWritten ? null : await api.reportTranslation(false);
        if (t && (!t.language || (t.missing > 0 && !usable))) t = null;
        if (t && t.missing > 0) t = await api.reportTranslation(true);
        if (t && t.missing > 0) return setBottom("report"); // it says why they are not translated
        setSending({ translated: !!t, only: c.id });
      } catch (e) {
        fail(e);
      }
    },
    [api, asWritten, usable, fail],
  );
  const canCheck = usable && analysis.state !== "running";
  const check = useCheck(api, comments, review?.head, canCheck, setComments);
  const picking = useRef(0);
  const unpick = useCallback(() => {
    picking.current++;
    setPicked(null);
  }, []);
  // A question somebody is writing is not lost to a click beside it; Esc closes it.
  const writing = () => !!document.querySelector<HTMLTextAreaElement>(".pick-bar textarea")?.value.trim();
  const onPick = useCallback<OnPick>(
    async (surface, from, to, ask = false) => {
      if (writing()) return;
      const asked = ++picking.current;
      const info = from && to && !isLibrary(surface.path) ? await api.fragment(surface.path, from, to).catch(() => null) : null;
      if (asked !== picking.current) return;
      if (info?.levels.length) setPicked({ ...info, surface, level: 0, asking: ask && usable });
      else setPicked(null);
      if (ask && !(usable && info?.levels.length)) guideCommands.current?.ask(); // about the code at the cursor in general
    },
    [usable],
  );
  const pickedCode = picked?.levels[picked.level];
  const pickedOn = picked?.surface;
  useEffect(() => {
    if (!pickedOn || !pickedCode) return;
    const onDown = (e: MouseEvent) => {
      if (e.target instanceof Element && e.target.closest(".pick-bar")) return;
      if (!pickedOn.holds(e, pickedCode) && !writing()) unpick(); // a click on other code picks there when the button is released
    };
    window.addEventListener("mousedown", onDown, true);
    return () => window.removeEventListener("mousedown", onDown, true);
  }, [pickedOn, pickedCode, unpick]);
  useEffect(() => {
    if (!pickedOn || !pickedCode) return;
    pickedOn.mark(pickedCode);
    return () => pickedOn.mark(null);
  }, [pickedOn, pickedCode]);
  useEffect(unpick, [unpick, active]);
  const [spot, setSpot] = useState<{ path: string; line: number } | null>(null);
  const [atCursor, setAtCursor] = useState<CodeSymbol | null>(null);
  const resting = useRef<ReturnType<typeof setTimeout>>(undefined);
  const follow = useCallback(() => {
    clearTimeout(resting.current);
    resting.current = setTimeout(() => setSpot(active && !isLibrary(active) ? { path: active, line: cursor.current.line } : null), 250);
  }, [active]);
  useEffect(follow, [follow, stack]);
  useEffect(() => {
    if (!ready || !spot || spot.line < 1 || !isCode(spot.path)) {
      setAtCursor(null);
      return;
    }
    let late = false;
    api.at(spot.path, spot.line).then(
      (s) => late || setAtCursor((old) => (old?.id === s?.id ? old : s)),
      () => late || setAtCursor(null),
    );
    return () => {
      late = true;
    };
  }, [ready, spot]);

  // The ways down from the function at the cursor, and which changed functions were looked at.
  const [openedAt, setOpened] = useState<ReadonlyMap<string, Opened | string>>(new Map());
  const opened = useMemo<ReadonlySet<string>>(() => new Set(openedAt.keys()), [openedAt]);
  const markOpened = useCallback(({ symbol: { id, loc } }: Fn) => {
    const at = { id, path: loc.path, from: loc.startLine ?? loc.line, to: loc.endLine ?? loc.line };
    setOpened((o) => (typeof (o.get(id) ?? "") === "object" ? o : new Map([...o, [id, at]])));
  }, []);
  const forkMap = useMemo(() => (tree && start.functions?.length ? mapOf(tree, start.functions) : null), [tree, start.functions]);
  const forkAt = useMemo(() => (forkMap && spot && spot.path === active ? functionAt(forkMap, spot.path, spot.line) : null), [forkMap, spot, active]);
  useEffect(() => {
    if (forkAt?.change) markOpened(forkAt);
  }, [forkAt, markOpened]);
  const forks = useMemo(() => (forkMap && forkAt ? forksOf(forkMap, forkAt.symbol.id, opened, reviewed) : []), [forkMap, forkAt, opened, reviewed]);
  const unopened = useMemo(() => (forkMap ? neverOpened(forkMap, opened, reviewed) : []), [forkMap, opened, reviewed]);
  const step = useMemo(() => (forkMap ? nextStep(forkMap, stack, forkAt?.symbol.id ?? null, opened, reviewed) : null), [forkMap, stack, forkAt, opened, reviewed]);

  // The place in the review is saved shortly after every move, once the old one is restored.
  const here = useRef<Omit<Place, "v" | "blocks"> | null>(null);
  here.current = review && { head: review.head, tabs: tabs.open, usedTabs: tabs.used, keptTabs: tabs.kept, stack, future, bottom, filesMode, dismissed: [...oldDismissed], opened: [...openedAt.values()], whole: [...wholeFiles], overviewClosed };
  const restored = useRef(false);
  const saving = useRef<ReturnType<typeof setTimeout>>(undefined);
  /** Unfinished comments, and questions that are not sent, as they were saved last. */
  const keptDrafts = useRef("[]");
  const keptUnsent = useRef("{}");
  const draftsKept = () => JSON.stringify(unsaved()) === keptDrafts.current;
  const unsentKept = () => JSON.stringify(unsent()) === keptUnsent.current;
  /** Saves the place now instead of a moment later. */
  const putPlace = useCallback(async (leaving = false) => {
    clearTimeout(saving.current);
    saving.current = undefined;
    const p = here.current;
    if (!p || !restored.current) return;
    const { stack } = navReducer(p, { type: "cursor", ...cursor.current });
    const spots = p.tabs.flatMap((path) => {
      const at = path === stack[stack.length - 1]?.path ? undefined : spotIn.current.get(path);
      return at?.line ? [{ path, side: at.side, line: at.line, col: at.col ?? 1 }] : [];
    });
    const drafts = unsaved();
    const questions = unsent();
    try {
      await api.setPlace({ ...p, v: 1, stack, blocks: [...openBlocks.current], spots, drafts, unsent: questions }, leaving);
      keptDrafts.current = JSON.stringify(drafts);
      keptUnsent.current = JSON.stringify(questions);
    } catch {
      // Not worth a message: leaving with an unfinished comment asks.
    }
  }, []);
  const savePlace = useCallback(() => {
    if (!restored.current) return;
    saving.current ??= setTimeout(() => void putPlace(), 400);
  }, [putPlace]);
  // A page that is closed or loaded again does not wait for the last move to be saved. One that
  // has nothing to save stays silent: another tab may have moved on in the same review.
  useEffect(() => {
    const gone = () => void (saving.current !== undefined && putPlace(true));
    window.addEventListener("pagehide", gone);
    return () => window.removeEventListener("pagehide", gone);
  }, [putPlace]);
  /** Before the page is loaded again: the place is saved now. Returns what would be lost, or "". */
  const leave = useCallback(async () => {
    if (writingToGuide()) return "Send or clear what you are writing to the guide first";
    await putPlace();
    const [first] = unsaved(); // it is there again after loading, if it could be kept
    if (first && !draftsKept()) return `The ${first.kind ? "comment" : "reply"} at ${baseName(first.path)}:${first.line} could not be kept: save or close it first`;
    if (!unsentKept()) return "Your question to the guide could not be kept: send or clear it first";
    return "";
  }, [putPlace]);
  // Unfinished comments are kept with the place. The browser asks before a tab is closed that has a text which
  // is not kept; an editor cannot ask, and would only refuse to close.
  useEffect(() => {
    const ask = (e: BeforeUnloadEvent) => {
      if (!bridge.connected() && (!draftsKept() || !unsentKept() || writingToGuide())) e.preventDefault();
    };
    window.addEventListener("beforeunload", ask);
    return () => window.removeEventListener("beforeunload", ask);
  }, []);
  useEffect(savePlace, [savePlace, tabs, stack, future, bottom, filesMode, oldDismissed, openedAt, wholeFiles, overviewClosed]);
  // The tab of a file with an unfinished comment stays, so that the comment is found again.
  useEffect(
    () =>
      onDrafts(() => {
        setTabs((t) => unsaved().reduce((all, d) => use(all, d.path), t));
        savePlace();
      }),
    [savePlace],
  );
  useEffect(() => onUnsent(savePlace), [savePlace]);

  useEffect(() => {
    if (!review || restored.current) return;
    const changed = review.files.map((f) => f.path);
    api
      .place()
      .catch(() => null)
      // Other code than it was saved for: only files that are still there can be opened.
      .then(async (saved): Promise<[unknown, string[]]> => [saved, isFor(saved, review.head) ? changed : [...changed, ...(await api.files().catch(() => []))]])
      .then(([saved, files]) => {
        if (restored.current) return;
        restored.current = true;
        const p = restorePlace(saved, review.head, files);
        const known = new Set(files);
        const [lost] = restoreDrafts(p?.drafts, isFor(saved, review.head), (path) => known.has(path));
        restoreUnsent(p?.unsent);
        if (lost) fail(new Error(`${lost.path} is gone, and with it the place of what you were writing: ${lost.body}`));
        editor.redraw();
        if (!p || here.current?.stack.length) return; // nothing to restore, or the reviewer was faster
        openBlocks.current = new Set(p.blocks);
        setTabs({ open: p.tabs, used: p.usedTabs ?? [], kept: p.keptTabs ?? [] });
        setBottom(p.bottom);
        if (p.filesMode === "all") setFilesMode("all");
        setOverviewClosed(p.overviewClosed === true);
        setWholeFiles(new Set(p.whole ?? []));
        setOldDismissed(new Set(p.dismissed ?? []));
        setOpened((o) => new Map([...(p.opened ?? []).map((x) => [typeof x === "string" ? x : x.id, x] as const), ...o]));
        for (const { path, ...at } of p.spots ?? []) if (!spotIn.current.has(path)) spotIn.current.set(path, at);
        navigate({ type: "restore", nav: p });
        const top = p.stack[p.stack.length - 1];
        if (!top) return;
        if (top.line > 0) ensure(top.path, { ranges: [{ from: top.line - 3, to: top.line + 3 }] });
        show(top);
      });
  }, [review, ensure, show]);

  /** Opens a file on its own: the dive starts over. Without a place it opens where the reader has left it. */
  const open = useCallback(
    (path: string, to?: Reveal, newTab = false) => {
      const r = to ?? (path === activeNow.current ? undefined : spotIn.current.get(path));
      const line = r?.side === "new" ? r.line : 0;
      const frame: Frame = { path, line, col: line ? r?.col : undefined, label: baseName(path), ...(line ? { range: { from: line - 3, to: line + 3 } } : {}) };
      navigate({ type: "reset", frames: [frame] });
      show(frame, r, newTab);
    },
    [show],
  );

  /** Opens a node of the route tree with the whole path to it. */
  const openRoute = useCallback(
    (frames: Frame[]) => {
      navigate({ type: "reset", frames });
      show(frames[frames.length - 1]);
    },
    [show],
  );

  /** The entry point of a difference, and from there to a place. */
  const openBehavior = useCallback(
    ({ entry }: Pick<BehaviorRoute, "entry">, to?: Frame) => {
      const route = tree?.routes.find((r) => r.entry.kind === entry.kind && r.entry.label === entry.label);
      const { site, label } = entry;
      const first = route ? framesTo(route, []) : [{ path: site.path, line: site.line, col: site.col, label, range: { from: site.line - 5, to: site.line + 5 } }];
      openRoute(to ? [...first, to] : first);
    },
    [openRoute, tree],
  );

  /** Goes one level deeper, remembering where the cursor was, or the line the way down started from. */
  const dive = useCallback(
    (frame: Frame, from?: number, newTab = false) => {
      if (from) cursor.current = { line: from, col: 1 };
      navigate({ type: "cursor", ...cursor.current });
      navigate({ type: "push", frame });
      show(frame, undefined, newTab);
    },
    [show],
  );

  /** To a changed function, with the way down to it. */
  const openFunction = useCallback((f: Fn) => openRoute(framesOf(tree, f.symbol)), [openRoute, tree]);
  /** The next place on the way through the whole change. */
  const goDeeper = () => {
    if (!forkMap) return;
    // The cursor may have moved a moment ago, and the bar follows it only when it rests.
    const at = active ? functionAt(forkMap, active, cursor.current.line) : null;
    const been = at ? new Set([...opened, at.symbol.id]) : opened;
    if (at) markOpened(at);
    const next = nextStep(forkMap, stack, at?.symbol.id ?? null, been, reviewed);
    if (!next) return setNotice({ text: "Every changed function was opened", x: window.innerWidth - 440, y: 80 });
    if (next.kind === "start") return openFunction(next.to);
    if (next.kind === "back") navigate({ type: "to", index: next.index });
    dive(symbolFrame(next.to.symbol), next.site.line);
  };

  const goTo = useCallback(
    (index: number) => {
      if (index < 0 || index >= stack.length - 1) return;
      navigate({ type: "cursor", ...cursor.current });
      navigate({ type: "to", index });
      show(stack[index]);
    },
    [show, stack],
  );
  const back = useCallback(() => goTo(stack.length - 2), [goTo, stack.length]);
  const forward = useCallback(() => {
    if (future.length === 0) return;
    navigate({ type: "cursor", ...cursor.current });
    navigate({ type: "forward" });
    show(future[0]);
  }, [show, future]);

  const close = (path: string) => {
    const n = shut(tabs, path);
    setTabs(n);
    if (active !== path) return;
    if (n.open.length > 0) open(n.open[n.open.length - 1]);
    else navigate({ type: "reset", frames: [] });
  };

  const showUsages = useCallback(
    async (symbol: CodeSymbol, at: { x: number; y: number }, from?: number) => {
      const asked = visit.current;
      try {
        const u = await api.references(symbol.id);
        if (asked !== visit.current) return;
        if (u.locations.length === 0) setNotice({ text: `No usages of ${symbolLabel(symbol)} in this repository`, ...at });
        else setUsages({ symbol, usages: u, from });
      } catch (e) {
        fail(e);
      }
    },
    [fail],
  );

  /** What implements a symbol; asked about once. */
  const implementers = useRef(new Map<string, Promise<Implementations>>());
  const implementationsOf = useCallback((id: string) => {
    let found = implementers.current.get(id);
    if (!found) {
      implementers.current.set(id, (found = api.implementations(id)));
      // A failure, or a program that is just starting, may be over the next time.
      const forget = () => implementers.current.delete(id);
      found.then((r) => r.unknown && forget(), forget);
    }
    return found;
  }, []);
  const [implementations, setImplementations] = useState<{ symbol: CodeSymbol; symbols: CodeSymbol[]; from?: number } | null>(null);
  const openImplementation = useCallback(
    (s: CodeSymbol, at: { x: number; y: number }, from?: number, newTab = false) => (canOpen(s) ? dive(symbolFrame(s), from, newTab) : setNotice({ text: s.signature, ...at })),
    [dive],
  );
  /** Leads to the only implementation, or lists them. */
  const showImplementations = useCallback(
    async (symbol: CodeSymbol, at: { x: number; y: number }, from?: number) => {
      const asked = visit.current;
      try {
        const { symbols, unknown } = await implementationsOf(symbol.id);
        if (asked !== visit.current) return;
        if (unknown) setNotice({ text: `Implementations of ${symbolLabel(symbol)} are not known: ${unknown}`, ...at });
        else if (symbols.length === 0) setNotice({ text: `Nothing in this repository implements ${symbolLabel(symbol)}`, ...at });
        else if (symbols.length === 1) openImplementation(symbols[0], at, from);
        else setImplementations({ symbol, symbols, from });
      } catch (e) {
        fail(e);
      }
    },
    [fail, implementationsOf, openImplementation],
  );

  /** Resolves the symbol under the cursor, or explains why it cannot. */
  const resolve = useCallback(
    async (t: CursorTarget): Promise<Definition | null> => {
      const say = (text: string) => setNotice({ text, x: t.x, y: t.y });
      if (analysis.state !== "ready") {
        say(analysis.state === "running" ? "Code analysis is still running" : "No code analysis for this review");
        return null;
      }
      if (t.line === 0) {
        say("Deleted line: navigation works on the new version only");
        return null;
      }
      if (!isLibrary(t.path) && !hasLinks(t.path)) {
        say(noLinks(t.path));
        return null;
      }
      const asked = visit.current;
      try {
        const s = await api.definition(t.path, t.line, t.col);
        return asked === visit.current ? s : null;
      } catch (e) {
        if (asked !== visit.current) return null;
        if (e instanceof ApiError && e.status === 404) say("No definition found here");
        else fail(e);
        return null;
      }
    },
    [analysis.state, fail],
  );

  /** What a name in the code means; every place is asked about once. */
  const known = useRef(new Map<string, Promise<Definition | null>>());
  const explain = useCallback(
    async ({ path, line, col }: { path: string; line: number; col: number }, qualifier?: number): Promise<Explained | null> => {
      if (!ready || !hasLinks(path) || isLibrary(path) || line === 0) return null;
      const lookUp = (c: number) => {
        const key = `${path}:${line}:${c}`;
        let found = known.current.get(key);
        if (!found) known.current.set(key, (found = api.definition(path, line, c).catch(() => null)));
        return found;
      };
      const [symbol, pkg] = await Promise.all([lookUp(col), qualifier ? lookUp(qualifier) : null]);
      if (!symbol) return null;
      const renamed = pkg?.kind === "package" && pkg.signature.startsWith(`import ${pkg.name} `);
      return { symbol, ...(renamed ? { renamed: pkg } : {}) };
    },
    [ready],
  );
  const same = useCallback((path: string, line: number, col: number) => (ready && !isLibrary(path) ? api.same(path, line, col) : Promise.resolve([])), [ready]);
  const onHint = useCallback((e: Explained | null, at?: HintAt, held = false) => setHint(e && at ? { ...e, at, held } : null), []);
  useEffect(() => {
    if (!hint) return;
    const hide = () => setHint(null);
    const onKey = (e: KeyboardEvent) => e.key !== "Control" && e.key !== "Meta" && hide();
    window.addEventListener("scroll", hide, true);
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("scroll", hide, true);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [hint]);

  const onDefinition = useCallback(
    async (t: CursorTarget, from?: number) => {
      if (isLibrary(t.path)) return setNotice({ text: "This is library code: the way in ends here", x: t.x, y: t.y });
      const s = await resolve(t);
      if (!s) return;
      if (!canOpen(s)) setNotice({ text: s.signature, x: t.x, y: t.y });
      else if (s.loc.path === t.path && s.loc.line === t.line) showUsages(s, t, from); // already at the declaration
      else dive(symbolFrame(s.alias && !s.alias.loc.external ? s.alias : s), from, t.beside); // an alias itself says little
    },
    [dive, resolve, showUsages],
  );

  /** Files a short path in an answer may stand for. */
  const [sameName, setSameName] = useState<{ written: string; paths: string[]; line: number } | null>(null);
  /** Opens a place the guide mentions, in any file of the project. */
  const openPlace = useCallback(
    async (written: string, line: number) => {
      const asked = visit.current;
      const at = { x: window.innerWidth - 440, y: 80 };
      const paths = await api.guideFiles(written).catch(() => null);
      if (asked !== visit.current) return;
      if (!paths) return setNotice({ text: `${written} could not be opened, try again`, ...at });
      if (paths.length === 0) return setNotice({ text: `${written} is not in this commit`, ...at });
      if (paths.length > 1) return setSameName({ written, paths, line });
      const [path] = paths;
      dive({ path, line, label: line ? `${baseName(path)}:${line}` : baseName(path), ...(line ? { range: { from: line - 5, to: line + 5 } } : {}) });
    },
    [dive],
  );

  // Inside an editor: it asks for the line it is at, and opens the one on screen.
  const inEditor = useSyncExternalStore(bridge.subscribe, bridge.connected);
  const loaded = review !== null;
  useEffect(() => {
    if (!loaded) return;
    bridge.onShow(async ({ path, line }) => {
      const known = await api.files().catch(() => null);
      if (known && !known.includes(path)) return setNotice({ text: `${path} is not in this commit`, x: window.innerWidth - 440, y: 80 });
      dive({ path, line, label: line ? `${baseName(path)}:${line}` : baseName(path), ...(line ? { range: { from: line - 5, to: line + 5 } } : {}) });
    });
    return () => bridge.onShow(null);
  }, [loaded, dive]);

  /** Names the guide mentions; several equally good declarations open a list. */
  const [choice, setChoice] = useState<{ name: string; symbols: Definition[] } | null>(null);
  const links = useMemo<CodeLinks>(() => {
    const open: CodeLinks["open"] = (name, symbols, at) => {
      const [s] = symbols;
      if (symbols.length > 1) setChoice({ name, symbols });
      else if (!canOpen(s)) setNotice({ text: s.signature, ...at });
      else dive(symbolFrame(s.alias && !s.alias.loc.external ? s.alias : s));
    };
    return { resolve: resolveNames, open };
  }, [dive]);

  const onUsages = useCallback(
    async (t: CursorTarget, from?: number) => {
      const s = await resolve(t);
      if (s) showUsages(s, t, from);
    },
    [resolve, showUsages],
  );

  const onImplementations = useCallback(
    async (t: CursorTarget, from?: number) => {
      if (isLibrary(t.path)) return setNotice({ text: "This is library code: the way in ends here", x: t.x, y: t.y });
      const s = await resolve(t);
      if (s) void showImplementations(s, t, from);
    },
    [resolve, showImplementations],
  );
  // The bar offers implementations only where there are some.
  const pickedSymbol = picked && !picked.asking && ready && hasLinks(picked.surface.path) ? pickedCode?.symbol : undefined;
  const [implementedId, setImplementedId] = useState<string | null>(null);
  useEffect(() => {
    if (!pickedSymbol) return;
    let late = false;
    implementationsOf(pickedSymbol).then(
      (r) => late || setImplementedId(r.symbols.length > 0 ? pickedSymbol : null),
      () => late || setImplementedId(null),
    );
    return () => {
      late = true;
    };
  }, [pickedSymbol, implementationsOf]);

  const mark = useCallback(
    (ids: string[], on: boolean) => {
      const n = { ...marks.current };
      for (const id of ids) {
        if (on) n[id] = true;
        else delete n[id];
      }
      marks.current = n;
      setReviewed(n);
      Promise.all(ids.map((id) => api.setReviewed(id, on))).catch(fail);
    },
    [fail],
  );
  const markFile = (f: FileSummary) => {
    const { ids, on } = toggleFile(f.hunks, marks.current);
    mark(ids, on);
    return on;
  };
  /** Marks the file on screen and goes on with the next one; taking the mark back stays here. */
  const finishFile = (f: FileSummary) => {
    if (!markFile(f)) return;
    const next = nextToReview(review?.files ?? [], f.path, marks.current);
    if (next) open(next);
    else setNotice({ text: "All files are reviewed", x: window.innerWidth - 440, y: 80 });
  };

  const handlers: CommentHandlers = useMemo(
    () => ({
      add: async (a, kind, body) => {
        if (!active) return;
        await api.addComment({ path: active, side: a.side, line: a.line, hunkId: a.hunkId, kind, body });
        setTabs((t) => use(t, active));
        await reloadComments().catch(fail); // it is saved in any case
      },
      update: async (id, kind, body) => {
        await api.updateComment(id, kind, body);
        await reloadComments().catch(fail);
      },
      remove: async (id) => {
        await api.deleteComment(id);
        await reloadComments().catch(fail);
      },
      links,
      openPlace,
      finishHint,
      settle,
      openThere,
      service,
      resolveComment: (c) => void resolveComment(c),
      updateThere: discussions.on ? (c) => void updateThere(c) : undefined,
      resolve: resolveTalk,
      reply: replyToTalk,
      toggleReviewed: (hunkId) => {
        mark([hunkId], !marks.current[hunkId]);
        if (active) setTabs((t) => use(t, active));
      },
    }),
    [active, reloadComments, fail, mark, links, openPlace, finishHint, settle, openThere, service, resolveComment, discussions.on, updateThere, resolveTalk, replyToTalk],
  );

  const toSettle = comments.filter(toConfirm).length;
  const fileHints = useMemo(() => hints.filter((h) => h.path === active), [hints, active]);
  const fileComments = useMemo(() => comments.filter((c) => c.path === active && !c.settled), [comments, active]);
  const fileTalks = useMemo(() => inCode(discussions.list, active), [discussions.list, active]);
  const editor = useEditorComments(active ?? "", fileComments, fileHints, fileTalks, handlers);

  // What people have written is in sight, also on lines the diff leaves out.
  const shownDoc = files.view.doc;
  useEffect(() => {
    if (!active || !shownDoc) return;
    const lines = [...fileComments, ...fileTalks, ...unsaved().filter((d) => d.path === active)].filter((x) => x.side === "new" && x.line > 0).map((x) => x.line);
    const hidden = lines.filter((n) => metaIndexFor(shownDoc.lineMeta, "new", n) < 0);
    if (hidden.length) ensure(active, { ranges: hidden.map((n) => ({ from: n - 3, to: n + 3 })) });
  }, [active, shownDoc, fileComments, fileTalks, ensure]);

  const commented = useMemo(() => new Set([...fileComments.filter((c) => c.side === "new").map((c) => c.line), ...fileHints.map((h) => h.line), ...fileTalks.filter((d) => d.side === "new").map((d) => d.line)]), [fileComments, fileHints, fileTalks]);
  /** The source of a declaration; it never changes during a review. */
  const texts = useRef(new Map<string, Promise<Block>>());
  const loadCode = useCallback((id: string) => {
    let block = texts.current.get(id);
    if (!block) {
      block = api.block(id);
      texts.current.set(id, block);
      block.catch(() => texts.current.delete(id)); // may work next time
    }
    return block;
  }, []);
  const loadBlock = useCallback((id: string) => loadCode(id).then((b) => b.text), [loadCode]);
  const askAboutMarker = useCallback(
    async (m: Marker) => {
      const info = await api.fragment(m.path, { line: m.line, col: 1 }, { line: m.line + 1, col: 1 }).catch(() => null); // all of the line
      const piece = info?.levels[0];
      if (piece) guideCommands.current?.askAbout(questionAbout(m), piece, m.path, info.within);
      else fail(new Error(`${m.path}:${m.line} could not be read, try again`));
    },
    [fail],
  );
  const contextHandlers = useMemo<ContextHandlers>(
    () => ({
      loadBlock,
      blocks: {
        get: (id) => openBlocks.current.has(id),
        set: (id, open) => {
          if (open) openBlocks.current.add(id);
          else openBlocks.current.delete(id);
          savePlace();
        },
      },
      dive,
      markerName: (kind) => kindName(allMarkers.kinds, kind),
      markers: {
        ask: usable ? (m) => void askAboutMarker(m) : undefined,
        comment: async (m, kind, body) => {
          await handlers.add({ side: "new", line: m.line, hunkId: m.hunkId }, kind, body);
          finishMarker(m, "commented");
        },
        dismiss: (m) => finishMarker(m, "dismissed"),
        dive,
      },
      showUsages: (s, from) => showUsages(s, { x: window.innerWidth / 2 - 200, y: 60 }, from),
      definition: onDefinition,
      usages: onUsages,
      implementations: onImplementations,
      showImplementations: (s, at, from) => void showImplementations(s, at, from),
      explain,
      onHint,
      underMouse,
      openRoute: (e) => {
        const index = tree?.routes.findIndex((r) => r.entry.kind === e.kind && r.entry.label === e.label) ?? -1;
        if (index >= 0) setWantedRoute({ index });
        else if (e.at === "site") dive(symbolFrame(e.symbol), e.line);
        else if (e.site) dive({ path: e.site.path, line: e.site.line, col: e.site.col, label: e.label, range: { from: e.site.line - 5, to: e.site.line + 5 } }, e.line);
      },
      onPick,
    }),
    [loadBlock, savePlace, dive, showUsages, onDefinition, onUsages, onImplementations, showImplementations, explain, onHint, onPick, tree, allMarkers.kinds, usable, askAboutMarker, handlers, finishMarker],
  );
  // Flow: the route as a picture, next to the files. It steps back when code is opened.
  const [flow, setFlow] = useState<"closed" | "behind" | "front">("closed");
  const [inFlow, setInFlow] = useState<string | null>(null); // asked for from a line; else the declaration at the cursor
  const cursorId = atCursor?.id ?? null;
  useEffect(() => setInFlow(null), [cursorId]);
  const places = useMemo(() => tree && placesOf(tree), [tree]);
  const openFlow = useCallback((id: string | null) => {
    unpick(); // its bar belongs to the code below
    setInFlow(id);
    setFlow("front");
  }, [unpick]);
  const flowMarks = useFlowMarks(active ? places?.get(active) : undefined, openFlow);

  const fileMarkers = useMemo(() => markers.filter((m) => m.path === active), [markers, active]);
  const around = useEditorContext((active && contexts[active]) || null, fileMarkers, commented, contextHandlers);
  const extensions = useMemo(() => [around.extensions, editor.extensions, flowMarks.extensions], [around.extensions, editor.extensions, flowMarks.extensions]);
  const { onView: onCommentsView } = editor;
  const { onView: onContextView } = around;
  const { onView: onFlowView } = flowMarks;
  const onView = useCallback(
    (v: EditorView | null) => {
      onCommentsView(v);
      onContextView(v);
      onFlowView(v);
    },
    [onCommentsView, onContextView, onFlowView],
  );

  const changedFile = (path: string | null) => review?.files.find((f) => f.path === path);
  const activeFile = changedFile(active);
  const isWhole = !!files.view.doc?.whole;
  const noWhole = files.tooLarge ? "This file is too large to show all of it" : onlyOneView(activeFile);
  const say = (text: string) => setNotice({ text, x: window.innerWidth - 440, y: 80 });
  /** Leads to a line one has written about; its file may be gone since. */
  const jumpTo = ({ path, side, line }: { path: string; side: Side; line: number }) => {
    if (allFiles && !changedFile(path) && !allFiles.includes(path)) return say(`${path} is not in this commit any more`);
    open(path, { side, line });
  };
  const toggleWhole = () => {
    if (!active) return;
    if (isWhole) {
      const { line } = cursor.current;
      if (line > 0) ensure(active, { ranges: [{ from: line - 3, to: line + 3 }] }); // the line being read stays
      return asDiff(active);
    }
    if (noWhole) return say(noWhole);
    if (writingOnDeleted(active)) return say("Save or close the comment on the deleted line first");
    setWholeFiles((w) => new Set([...w, active]));
  };
  const shownWhole = (path: string) => (path === active ? isWhole : wholeFiles.has(path) && !onlyOneView(review?.files.find((f) => f.path === path)));
  /** Points at the file on screen among all files of the project. */
  const locate = () => {
    if (!active) return;
    if (isLibrary(active)) return say("Code of a library is not among the files of the project");
    setFilesMode("all");
    setInTree({ path: active });
  };
  const openInEditor = () => {
    if (!active || !review) return;
    if (isLibrary(active)) return say("Code of a library is not among the files of the project");
    bridge.open({ path: active, line: cursor.current.line }, review.head);
  };
  const changedPaths = useMemo(() => new Set(review?.files.map((f) => f.path)), [review]);
  const paths = useMemo(() => [...new Set([...changedPaths, ...(allFiles ?? [])])], [changedPaths, allFiles]);
  const leaveFlow = () => {
    setFlow("behind");
    editor.focus();
  };
  /** The flow lies over the code one came from, so that is one step back. */
  const stepBack = () => (flow === "front" && active ? leaveFlow() : back());
  const run = (id: CommandId) => {
    if (id === "files") setQuickOpen(true);
    else if (id === "routes") {
      routeSearch.current?.focus();
      routeSearch.current?.select();
    }
    else if (id === "help") setHelp(true);
    else if (id === "flow") {
      if (flow === "front") leaveFlow();
      else openFlow((active && places?.get(active)?.get(cursor.current.line)?.id) || null);
    } else if (id === "back") stepBack();
    else if (id === "deeper") goDeeper();
    else if (id === "forward") forward();
    else if (id === "explain") guideCommands.current?.explain();
    else if (id === "ask" && picked && usable) setPicked({ ...picked, asking: true });
    else if (id === "ask") {
      if (underMouse.current?.("ask")) return;
      if (editorCommands.current) editorCommands.current(id);
      else guideCommands.current?.ask();
    }
    else if ((id === "wider" || id === "narrower") && picked) setPicked({ ...picked, level: Math.max(0, Math.min(picked.levels.length - 1, picked.level + (id === "wider" ? 1 : -1))) });
    else if (id === "locate") locate();
    else if (id === "editor") inEditor && openInEditor();
    else if (id === "whole") flow !== "front" && toggleWhole();
    else if (id === "fileReviewed") activeFile?.hunks.length && finishFile(activeFile);
    else if (id === "comment" || id === "reviewed") !isLibrary(active) && editor.run(id);
    else if ((id === "definition" || id === "usages" || id === "implementations") && underMouse.current?.(id)) return;
    else editorCommands.current?.(id);
  };
  const popup = quickOpen || help || usages !== null || implementations !== null || choice !== null || sameName !== null || modules !== null || rules || wish !== null || sending !== null;
  useGlobalKeys(run, stepBack, popup);

  const trail = useMemo(() => stack.map((f) => f.label), [stack]);

  const { fd, doc, empty } = files.view;
  const title = review ? `${review.headRef} → ${review.baseRef}` : "rabbithole";
  useEffect(() => {
    document.title = `rabbithole · ${title}`;
  }, [title]);

  if (error && !review) return <div className="fatal">rabbithole: {error}</div>;
  if (!review) return <div className="loading">Loading review…</div>;

  const nothing = review.files.length === 0;
  const startPanel = (
    <StartPanel
      start={start}
      reviewed={reviewed}
      differently={behavior?.routes.length ?? 0}
      onBehavior={() => setBottom("behavior")}
      message={panelMessage(analysis, tree, review.files.some((f) => isCode(f.path)), nothing)}
      onRead={(f) => openRoute(framesOf(tree, f))}
      onFile={(p) => open(p)}
    />
  );
  const reportName = `review-${review.headRef.replace(/[^A-Za-z0-9._-]+/g, "-")}.md`;
  const totalHunks = review.files.reduce((n, f) => n + f.hunks.length, 0);
  const filesToReview = review.files.filter((f) => f.hunks.length > 0);
  const doneFiles = filesToReview.filter((f) => fileMark(f.hunks, reviewed).state === "done").length;
  const doneHunks = review.files.reduce((n, f) => n + f.hunks.filter((h) => reviewed[h]).length, 0);

  return (
    <>
      <Layout
        header={
          <>
            <span className="brand">
              <img src="/icon.svg" alt="" />
              rabbithole
              <Version v={review.version} onCheck={() => setUpdateChecks((n) => n + 1)} />
            </span>
            <span className="range">
              {review.link ? (
                <>
                  <a href={review.link} target="_blank" rel="noreferrer" title={review.link}>
                    {review.headRef}
                  </a>{" "}
                  → {review.baseRef}
                </>
              ) : (
                title
              )}
            </span>
            <span className="shas" title={review.uncommitted ? "Everything in your working copy that is not committed is in the review: staged, unstaged and new files" : undefined}>
              {comparedText(review)}
            </span>
            <span className="progress" title="Reviewed so far">
              ✓ {doneFiles}/{filesToReview.length} files · {doneHunks}/{totalHunks} changes
            </span>
            {markersLoaded && (
              <button className={`marker-count${markers.length || notChecked(analysis) ? " some" : ""}`} onClick={() => setBottom("markers")} title={notChecked(analysis) || "What the rules have found in this change; click to see the list"}>
                ⚑ {markers.length}
                <span className="marker-word"> {markers.length === 1 ? "marker" : "markers"}</span>
              </button>
            )}
            <AnalysisStatus analysis={analysis} />
            <NewsBar api={api} head={review.head} onLeave={leave} />
            <UpdateBar api={api} version={review.version} onLeave={leave} checks={updateChecks} />
            {review.warnings.map((w) => (
              <span key={w} className="warning" title={w}>
                ⚠ {w}
              </span>
            ))}
            {error && (
              <span className="warning" onClick={() => setError(null)} title="Dismiss">
                ⚠ {error}
              </span>
            )}
            <button className="keys-button" onClick={() => setHelp(true)} title={`Keyboard shortcuts (${keysOf("help")})`}>
              Keys
            </button>
          </>
        }
        routes={
          <RouteTree
            analysis={analysis}
            tree={tree}
            hasCode={review.files.some((f) => isCode(f.path))}
            nothing={nothing}
            onInstall={() => guideCommands.current?.languages()}
            reviewed={reviewed}
            hints={hints}
            onModules={(at) => setModules({ at })}
            drafts={drafts}
            search={routeSearch}
            wanted={wantedRoute}
            onFind={
              usable
                ? () => {
                    const tags = [...new Set(analysis.unseen.map((u) => u.tag))].join(", ");
                    guideCommands.current?.writeModule(`Find the handlers that are not visible where ${tags} is used. They are probably passed through a wrapper: write a module for it.`, `Module for hidden ${tags} handlers`);
                  }
                : undefined
            }
            onDive={openRoute}
            onDeleted={(path, line) => open(review.files.find((f) => f.oldPath === path)?.path ?? path, { side: "old", line })}
          />
        }
        files={<FileTree files={review.files} all={allFiles} mode={filesMode} onMode={setFilesMode} active={active} wanted={inTree} reviewed={reviewed} hints={hints} markers={markers} onOpen={(p) => (open(p), editor.focus())} onKeep={(p) => setTabs((all) => keep(all, p))} onToggleReviewed={markFile} />}
        center={
          <>
            <div className="tabs-bar">
            <div className="tabs">
              {tabs.open.map((t) => (
                <div
                  key={t}
                  title={`${shownPath(t)}${isLibrary(t) ? `\nCode of a library, not part of the change` : ""}${passing(tabs, t, isDone.current) ? "\nCloses when you go on. Double click to keep it." : ""}`}
                  className={`tab${t === active && flow !== "front" ? " active" : ""}${passing(tabs, t, isDone.current) ? " passing" : ""}${isLibrary(t) ? " library" : ""}`}
                  onDoubleClick={() => setTabs((all) => keep(all, t))}
                  onClick={() => {
                    if (t !== active) return open(t);
                    setFlow((f) => (f === "front" ? "behind" : f));
                    editor.focus();
                  }}
                  onMouseDown={(e) => e.button === 1 && e.preventDefault()} // no autoscroll
                  onAuxClick={(e) => e.button === 1 && close(t)}
                >
                  {t.split("/").pop()}
                  {shownWhole(t) && (
                    <span className="tab-whole" title={`Shown whole, without what was deleted (${keysOf("whole")} for the diff)`}>
                      whole
                    </span>
                  )}
                  <span
                    className="close"
                    onClick={(e) => {
                      e.stopPropagation();
                      close(t);
                    }}
                  >
                    ×
                  </span>
                </div>
              ))}
              {flow !== "closed" && (
                <div className={`tab flow-tab${flow === "front" ? " active" : ""}`} title={`The route as a picture (${keysOf("flow")})`} onClick={() => setFlow("front")} onAuxClick={(e) => e.button === 1 && setFlow("closed")}>
                  ⇢ Flow
                  <span
                    className="close"
                    onClick={(e) => {
                      e.stopPropagation();
                      setFlow("closed");
                    }}
                  >
                    ×
                  </span>
                </div>
              )}
              <button className="tab-add" aria-label="Open a file" title={`Open a file by its name, path or link (${keysOf("files")})`} onClick={() => setQuickOpen(true)}>
                +
              </button>
            </div>
            {active && !isLibrary(active) && flow !== "front" && (
              <ViewModes
                whole={isWhole}
                noWhole={noWhole}
                only={only}
                noOnly={noLinks(active)}
                located={located}
                onWhole={toggleWhole}
                onOnly={() => (hasLinks(active) ? editorCommands.current?.("only", true) : say(noLinks(active)))}
                onLocate={locate}
                onEditor={inEditor ? openInEditor : undefined}
              />
            )}
            </div>
            {flow === "front" && (
              <div className="flow-over">
                <FlowPanel large tree={tree} current={inFlow ?? cursorId} entry={stack[0]?.label ?? null} reviewed={reviewed} hints={hints} onDive={openRoute} />
              </div>
            )}
            {active && <Breadcrumb stack={stack} onTo={goTo} onForward={future.length > 0 ? forward : undefined}>
                {forkMap && isCode(active) && !isLibrary(active) && (
                  <NextButton next={step} at={forkAt} forks={forks} left={unopened} total={forkMap.order.length} onNext={goDeeper} onDown={(f, site) => dive(symbolFrame(f.symbol), site.line)} onOpen={openFunction} />
                )}
                {activeFile && activeFile.hunks.length > 0 && <ReviewedButton file={activeFile} reviewed={reviewed} onClick={() => finishFile(activeFile)} />}
              </Breadcrumb>}
            {!active && nothing && <NothingYet review={review} />}
            {!active && !nothing && (
              <div className="start-page">
                {startPanel}
                <div className="empty">
                  Or pick a route or a file on the left, or press {keysOf("files")}. Press {keysOf("help")} to see all keys.
                </div>
              </div>
            )}
            {active && !doc && !empty && <div className="empty">Loading…</div>}
            {active && empty === "large" && (
              <div className="empty">
                Large diff collapsed. <button onClick={() => ensure(active, { full: true })}>Load anyway</button>
              </div>
            )}
            {active && empty === "binary" && <div className="empty">A binary file, there is nothing to read.</div>}
            {active && empty === "too-large" && <div className="empty">This file is too large to show here.</div>}
            {fd && empty === "no-text" && <div className="empty">No textual changes ({fd.status}).</div>}
            {active && doc && (
              <DiffView
                key={active}
                path={active}
                doc={doc}
                reviewed={reviewed}
                extensions={isLibrary(active) ? PLAIN : extensions}
                library={isLibrary(active)}
                onView={onView}
                reveal={reveal}
                onDefinition={onDefinition}
                onUsages={onUsages}
                onImplementations={onImplementations}
                commands={editorCommands}
                onOnly={setOnly}
                explain={explain}
                same={same}
                whole={files.all}
                onGo={({ side, line, col }) => {
                  if (side === "new") ensure(active, { ranges: [{ from: line - 3, to: line + 3 }] });
                  setReveal({ side, line, col });
                }}
                onNotice={(text, x, y) => setNotice({ text, x, y })}
                onHint={onHint}
                onPick={onPick}
                onLeave={onLeaveFile}
                onCursor={(line, col) => {
                  if (!writing()) unpick();
                  cursor.current = { line, col };
                  savePlace();
                  follow();
                }}
              />
            )}
          </>
        }
        right={<GuidePanel api={api} head={review.head} empty={review.files.length === 0} ready={analysis.state !== "running"} symbol={atCursor} trail={trail} place={spot} onOpen={openPlace} links={links} onUsable={setUsable} onModuleAnswer={countDrafts} showOverview={!overviewClosed} onShowOverview={(on) => setOverviewClosed(!on)} onHints={setAllHints} hints={hints} dismissed={dismissedHints} onRestore={(h) => finishHint(h, "")} commands={guideCommands} />}
        bottom={
          <>
            <div className="tabs bottom-tabs">
              <div className={`tab${bottom === "start" ? " active" : ""}`} onClick={() => setBottom("start")} title="What to read first, and why">
                Start here
              </div>
              <div className={`tab${bottom === "behavior" ? " active" : ""}`} onClick={() => setBottom("behavior")} title="What entry points read, write and call now, and did not before">
                Behavior{behavior?.compared && ` (${behavior.routes.length})`}
              </div>
              <div className={`tab${bottom === "input" ? " active" : ""}`} onClick={() => setBottom("input")} title="Where values from requests go, and what checks them on the way">
                Input{input?.known && ` (${countValues(input.routes)})`}
              </div>
              <div className={`tab${bottom === "comments" ? " active" : ""}`} onClick={() => setBottom("comments")} title={openTalks > 0 ? `${comments.length} of yours, ${openTalks} open discussions in ${review.headRef}` : undefined}>
                Comments ({comments.length}
                {openTalks > 0 && ` + ${openTalks}`})
                {toSettle > 0 && <span className="tab-news" title="The guide thinks these may be dealt with"> · {toSettle} to confirm</span>}
              </div>
              <div className={`tab${bottom === "markers" ? " active" : ""}`} onClick={() => setBottom("markers")} title="What the rules have found in this change">
                Markers{markersLoaded && ` (${markers.length})`}
              </div>
              <div className={`tab${bottom === "report" ? " active" : ""}`} onClick={() => setBottom("report")}>
                Report
              </div>
              <div className={`tab${bottom === "flow" ? " active" : ""}`} onClick={() => setBottom("flow")} title="The current route as a picture">
                Flow
              </div>
            </div>
            <div className="bottom-body">
              {bottom === "flow" ? (
                <FlowPanel tree={tree} current={atCursor?.id ?? null} entry={stack[0]?.label ?? null} reviewed={reviewed} hints={hints} onDive={openRoute} onLarge={() => openFlow(null)} />
              ) : bottom === "start" ? (
                startPanel
              ) : bottom === "behavior" ? (
                <BehaviorPanel
                  behavior={behavior}
                  waiting={noBehavior || (analysis.state === "running" || analysis.state === "ready" ? "Comparing with the code before the change…" : "This needs the code analysis, and there is none for this review.")}
                  onRoute={(r) => openBehavior(r)}
                  onEffect={(r, e) => openBehavior(r, { ...symbolFrame(e.at), line: e.line, col: 1 })}
                />
              ) : bottom === "input" ? (
                <InputPanel
                  input={input}
                  waiting={noInput || (analysis.state === "running" || analysis.state === "ready" ? "The code is being analyzed…" : "This needs the code analysis, and there is none for this review.")}
                  onRoute={(entry) => openBehavior({ entry })}
                  onStep={(entry, s) => openBehavior({ entry }, { ...symbolFrame(s.symbol), line: s.line, col: 1 })}
                />
              ) : bottom === "markers" ? (
                <MarkersPanel
                  all={allMarkers}
                  open={markers}
                  waiting={markersLoaded ? "" : "The code is being analyzed…"}
                  missed={notChecked(analysis)}
                  onJump={(m) => open(m.path, { side: "new", line: m.line })}
                  onToggle={toggleMarkers}
                  onDismiss={(m) => finishMarker(m, "dismissed")}
                  onRestore={(m) => finishMarker(m, "")}
                  onRules={() => setRules(true)}
                  drafts={ruleDrafts}
                />
              ) : bottom === "comments" ? (
                <>
                  <CommentsPanel
                    comments={comments}
                    head={review.head}
                    canCheck={canCheck}
                    links={links}
                    onOpen={openPlace}
                    onJump={jumpTo}
                    check={check}
                    onSettle={settle}
                  />
                  <DiscussionsList name={review.headRef} service={service} discussions={discussions} links={links} onOpen={openPlace} onJump={jumpTo} canCheck={canCheck} />
                </>
              ) : (
                <>
                  <NeverOpened functions={unopened} onOpen={openFunction} />
                  <ReportTab api={api} comments={comments} fileName={reportName} canTranslate={usable} asWritten={asWritten} onAsWritten={setAsWritten} onConfirm={() => setBottom("comments")} request={discussions.on ? review.headRef : ""} onSend={(translated) => setSending({ translated })} />
                </>
              )}
            </div>
          </>
        }
      />
      {modules && (
        <ModulesWindow
          api={api}
          initial={modules.at}
          onClose={() => setModules(null)}
          onOpen={(path, line, label) => {
            setModules(null);
            dive({ path, line, label, range: { from: line - 5, to: line + 5 } });
          }}
          onDrafts={countDrafts}
          onWrite={
            usable
              ? (m) => {
                  setModules(null);
                  setWish(m ? { title: `Change ${m.name}`, module: m.id } : { title: "New module" });
                }
              : undefined
          }
          onUpdate={async (show) => {
            const lost = await leave();
            if (lost) return lost;
            await api.reopen();
            if (show) keepModule(show);
            window.location.reload();
            return "";
          }}
        />
      )}
      {rules && (
        <RulesWindow
          api={api}
          onClose={() => setRules(false)}
          onOpen={({ path, line, text }) => {
            setRules(false);
            dive({ path, line, label: text, range: { from: line - 5, to: line + 5 } });
          }}
          onChanged={() => {
            countDrafts();
            reloadMarkers();
          }}
          onWrite={
            usable
              ? (r) => {
                  setRules(false);
                  setWish(r ? { title: `Change ${r.name}`, module: r.id, rule: true } : { title: "New rule", rule: true });
                }
              : undefined
          }
        />
      )}
      {wish && (
        <div className="qo-backdrop" onMouseDown={() => setWish(null)}>
          <div className="qo wish" role="dialog" aria-label={wish.title} onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => e.key === "Escape" && (e.stopPropagation(), setWish(null))}>
            <b>{wish.title}</b>
            <div className="ctx-dim">{wish.module ? "What should be different?" : wish.rule ? "What has your team agreed on? The guide looks at how the code keeps it now, writes a rule and tries it on the whole code." : "Which library, wrapper or framework starts your code? The guide looks at how it is used here and writes a module."}</div>
            <Composer
              ref={(e) => e?.focus()}
              rows={3}
              placeholder={wish.rule ? (wish.module ? "Leave out the code of migrations" : "Every consumer checks whether it has seen the message already") : wish.module ? "Also show the consumer group in the label" : "Cron jobs added with scheduler.Every(…)"}
              onSend={(text) => {
                guideCommands.current?.writeModule(text, wish.module ? wish.title : text.split("\n")[0], wish.module, wish.rule ? "rule" : "module");
                setWish(null);
              }}
            />
          </div>
        </div>
      )}
      {sending && <SendWindow api={api} comments={comments} request={review.headRef} translated={sending.translated} only={sending.only} onSent={() => (void reloadComments().catch(fail), void discussions.refresh())} onClose={() => setSending(null)} />}
      {help && <KeyHelp inEditor={inEditor} onClose={() => setHelp(false)} />}
      {quickOpen && (
        <QuickOpen
          paths={paths}
          changed={changedPaths}
          onPick={(p, { line, col }) => {
            setQuickOpen(false);
            const deleted = review.files.some((f) => f.path === p && f.status === "deleted");
            open(p, line > 0 ? { side: deleted ? "old" : "new", line, col } : undefined, true); // a file looked for stays beside the others
          }}
          findSymbols={ready ? api.symbols : undefined}
          onPickSymbol={(s) => {
            setQuickOpen(false);
            open(s.loc.path, { side: "new", line: s.loc.line, col: s.loc.col }, true);
          }}
          onClose={() => setQuickOpen(false)}
        />
      )}
      {usages && (
        <UsagesPopup
          symbol={usages.symbol}
          usages={usages.usages}
          onPick={(u, newTab) => dive({ path: u.path, line: u.line, col: u.col, label: `${baseName(u.path)}:${u.line}`, range: { from: u.line - 5, to: u.line + 5 } }, usages.from, newTab)}
          onClose={() => setUsages(null)}
        />
      )}
      {implementations && (
        <PickPopup
          title={`Implementations of ${symbolLabel(implementations.symbol)} (${implementations.symbols.length})`}
          rows={implementations.symbols.map((s) => ({ text: s.signature || symbolLabel(s), find: symbolLabel(s), place: symbolPlace(s), path: s.loc.path }))}
          hint={`Type to filter by package, path or text… ${keyLabel("Mod")} with a click or Enter: in a new tab`}
          onPick={(i, newTab) => {
            setImplementations(null);
            openImplementation(implementations.symbols[i], { x: window.innerWidth / 2, y: 120 }, implementations.from, newTab);
          }}
          onClose={() => setImplementations(null)}
        />
      )}
      {sameName && (
        <PickPopup
          title={`Files named ${sameName.written} (${sameName.paths.length})`}
          rows={sameName.paths.map((p) => ({ text: p, place: sameName.line ? `line ${sameName.line}` : "", path: p }))}
          onPick={(i) => {
            setSameName(null);
            void openPlace(sameName.paths[i], sameName.line);
          }}
          onClose={() => setSameName(null)}
        />
      )}
      {choice && (
        <PickPopup
          title={`Declarations of ${choice.name} (${choice.symbols.length})`}
          rows={choice.symbols.map((s) => ({ text: s.signature, place: symbolPlace(s), path: s.loc.path }))}
          onPick={(i) => {
            setChoice(null);
            links.open(choice.name, [choice.symbols[i]], { x: window.innerWidth / 2, y: 120 });
          }}
          onClose={() => setChoice(null)}
        />
      )}
      {picked && pickedCode && (
        <PickBar
          picked={picked}
          canAsk={usable}
          onAsking={() => setPicked({ ...picked, asking: true })}
          onAsk={(text) => {
            guideCommands.current?.askAbout(text, pickedCode, picked.surface.path, picked.within);
            if (active) setTabs((t) => use(t, active));
            unpick();
          }}
          onDefinition={(f, at) => {
            unpick();
            void onDefinition({ path: picked.surface.path, ...f.name, ...at }, picked.surface.from);
          }}
          onUsages={(f, at) => {
            unpick();
            void onUsages({ path: picked.surface.path, ...f.name, ...at }, picked.surface.from);
          }}
          onImplementations={
            pickedSymbol && pickedSymbol === implementedId
              ? (f, at) => {
                  unpick();
                  void onImplementations({ path: picked.surface.path, ...f.name, ...at }, picked.surface.from);
                }
              : undefined
          }
          onLevel={(level) => setPicked({ ...picked, level })}
          covered={popup}
          onClose={unpick}
        />
      )}
      {hint && <SymbolHint {...hint} loadBlock={loadCode} />}
      {notice && (
        <div className="notice" style={{ left: Math.min(notice.x, window.innerWidth - 420), top: notice.y + 4 }} onClick={() => setNotice(null)}>
          {notice.text}
        </div>
      )}
    </>
  );
}
