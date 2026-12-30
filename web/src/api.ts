import type { Done } from "./guide/finished";
import type { Found, Near } from "./guide/names";
import type { Thread } from "./guide/threads";
import { readEvents } from "./guide/stream";
import { Turns } from "./guide/turns";
import type { FragmentInfo, Spot } from "./pick/fragment";
import type { Place } from "./nav/place";
import type { Answerer, Behavior, Block, CodeSymbol, Comment, CommentKind, Companion, Definition, Discussion, FileContext, FileDiff, GuideEvent, GuideQuestion, Hint, Implementations, Input, Look, Marker, MarkerKind, ModelCheck, ModelRef, ModuleDraft, ModuleInfo, NameSpan, NewComment, News, Outgoing, ProviderInfo, RatedFunction, ReportTranslation, Review, ReviewSettings, RouteTree, Rule, RuleDraft, SendResult, SettingsInfo, Side, UpdateState, Usages, FoundTool, LanguageTool } from "./types";

/** Reads the one-time token from ?t= and removes it from the address bar. */
export function takeToken(): string {
  const url = new URL(window.location.href);
  const t = url.searchParams.get("t") ?? sessionStorageGet() ?? "";
  if (url.searchParams.has("t")) {
    url.searchParams.delete("t");
    window.history.replaceState(null, "", url.toString());
    sessionStorageSet(t);
  }
  return t;
}

// sessionStorage keeps the token across a reload of the same tab only.
function sessionStorageGet(): string | null {
  try {
    return window.sessionStorage.getItem("rabbithole.token");
  } catch {
    return null;
  }
}
function sessionStorageSet(t: string) {
  try {
    window.sessionStorage.setItem("rabbithole.token", t);
  } catch {
    /* storage unavailable: token lives in memory only */
  }
}

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message);
  }
}

export type Api = ReturnType<typeof createApi>;

export function createApi(token: string) {
  /** The commit this page shows, once it is known. */
  let head = "";
  /** For everything that waits for a model. */
  const turns = new Turns(3, 2);
  async function call<T>(method: string, path: string, body?: unknown, raw = false, keepalive = false, more: Record<string, string> = {}): Promise<T> {
    const res = await fetch(path, {
      method,
      keepalive,
      headers: { "X-Rabbithole-Token": token, ...(body ? { "Content-Type": "application/json" } : {}), ...more },
      body: body ? JSON.stringify(body) : undefined,
    });
    if (!res.ok) throw new ApiError(res.status, (await res.text()).trim() || res.statusText);
    if (res.status === 204) return undefined as T;
    return (raw ? await res.text() : await res.json()) as T;
  }
  /** Asks about the code of this page: refused when another window has switched to a newer version. */
  const code = <T,>(path: string, raw = false) => call<T>("GET", path, undefined, raw, false, head ? { "X-Rabbithole-Head": head } : {});
  const enc = (p: string) => p.split("/").map(encodeURIComponent).join("/");
  return {
    review: () =>
      call<Review>("GET", "/api/review").then((r) => {
        head = r.head;
        return r;
      }),
    diff: (path: string, full = false) => code<FileDiff>(`/api/diff/${enc(path)}${full ? "?full=1" : ""}`),
    content: (path: string, side: Side) => code<{ text: string; skipped?: "binary" | "large" }>(`/api/content/${enc(path)}?side=${side}`),
    /** Every file of the commit under review. */
    files: () => code<string[]>("/api/files"),
    comments: () => code<Comment[]>("/api/comments"),
    addComment: (c: NewComment) => call<Comment>("POST", "/api/comments", { ...c, head }),
    updateComment: (id: number, kind: CommentKind, body: string) =>
      call<Comment>("PATCH", `/api/comments/${id}`, { kind, body }),
    deleteComment: (id: number) => call<void>("DELETE", `/api/comments/${id}`),
    /** What people have written in the merge request; off: there is none to ask about. */
    discussions: () => call<{ discussions: Discussion[]; off?: boolean; problem?: string; settled?: boolean }>("GET", "/api/discussions"),
    /** The guide tells which open discussions are dealt with; this costs tokens. */
    checkDiscussions: () => turns.take("short", () => call<{ problem?: string; detail?: string }>("POST", "/api/discussions/check")),
    /** In the merge request itself. */
    resolveDiscussion: (id: string, resolved: boolean) => call<void>("PUT", `/api/discussions/${encodeURIComponent(id)}/resolved`, { resolved }),
    replyToDiscussion: (id: string, body: string) => call<void>("POST", `/api/discussions/${encodeURIComponent(id)}/replies`, { body }),
    /** The comments of the report as they would be in the merge request; nothing is sent. */
    outgoing: (translated: boolean) => call<Outgoing[]>("GET", `/api/send${translated ? "?translated=1" : ""}`),
    /** Writes comments to the merge request. Only after the reviewer has seen and confirmed them. */
    send: (comments: Outgoing[]) => call<SendResult[]>("POST", "/api/send", { comments }),
    modules: () => call<ModuleInfo[]>("GET", "/api/modules"),
    addModule: (code: string) => call<{ id: string }>("POST", "/api/modules", { code }),
    changeModule: (id: string, code: string) => call<{ id: string }>("PUT", `/api/modules/${id}`, { code }),
    /** Swaps the current and the previous version. */
    restoreModule: (id: string) => call<{ id: string }>("POST", `/api/modules/${id}/restore`, {}),
    deleteModule: (id: string) => call<{ id: string }>("DELETE", `/api/modules/${id}`),
    moduleExample: () => call<{ code: string }>("GET", "/api/modules/example"),
    drafts: () => call<ModuleDraft[]>("GET", "/api/drafts"),
    /** Turns a draft into a module of the user. */
    acceptDraft: (id: string) => call<{ id: string }>("POST", `/api/drafts/${id}/accept`, {}),
    discardDraft: (id: string) => call<void>("DELETE", `/api/drafts/${id}`),
    setModules: (off: string[]) => call<void>("PUT", "/api/modules", { off }),
    /** Analyzes the same commit again with the settings of now; the page has to be loaded again. */
    reopen: () => call<void>("POST", "/api/reopen"),
    /** Programs of languages, such as a language server, and whether they are there. */
    tools: () => call<LanguageTool[]>("GET", "/api/tools"),
    /** Downloads a program into the directory of rabbithole. */
    installTool: (id: string) => call<FoundTool>("POST", `/api/tools/${id}/install`, {}),
    news: () => call<News>("GET", "/api/news"),
    /** Serves the version with this head from now on; the page has to be loaded again. */
    switchTo: (head: string) => call<void>("POST", "/api/news", { head }),
    update: () => call<UpdateState>("GET", "/api/update"),
    /** Asks GitHub for a newer release now, not at the time of the next check. */
    checkUpdate: () => call<UpdateState>("GET", "/api/update?check=now"),
    /** Installs the latest release; rabbithole then starts again at the same address. */
    startUpdate: () => call<void>("POST", "/api/update", undefined, true),
    /** The guide tells which comments the new commits have settled. */
    checkComments: () => turns.take("short", () => call<{ comments: Comment[]; problem?: string; detail?: string }>("POST", "/api/comments/check")),
    settleComment: (id: number, settled: boolean) => call<void>("PUT", `/api/comments/${id}/settled`, { settled }),
    reviewed: () => call<Record<string, boolean>>("GET", "/api/reviewed"),
    setReviewed: (hunkId: string, on: boolean) =>
      call<void>(on ? "PUT" : "DELETE", `/api/reviewed/${encodeURIComponent(hunkId)}`),
    /** EventSource cannot send headers, so the token goes into the URL of this local server. */
    analysisEventsUrl: () => `/api/analysis/events?t=${encodeURIComponent(token)}`,
    routes: () => code<RouteTree>("/api/routes"),
    context: (path: string) => code<FileContext>(`/api/context/${enc(path)}`),
    block: (symbol: string) => code<Block>(`/api/block?symbol=${encodeURIComponent(symbol)}`),
    definition: (path: string, line: number, col: number) =>
      code<Definition>(`/api/definition?path=${encodeURIComponent(path)}&line=${line}&col=${col}`),
    /** All places of the file that name the same thing as the given one. */
    same: (path: string, line: number, col: number) => code<NameSpan[]>(`/api/same?path=${encodeURIComponent(path)}&line=${line}&col=${col}`),
    /** Functions, types and the like of the repository by a part of their name, the closest first. */
    symbols: (q: string) => code<CodeSymbol[]>(`/api/symbols?q=${encodeURIComponent(q)}`),
    references: (symbol: string) => code<Usages>(`/api/references?symbol=${encodeURIComponent(symbol)}`),
    /** What implements an interface or a method of one. */
    implementations: (symbol: string) => code<Implementations>(`/api/implementations?symbol=${encodeURIComponent(symbol)}`),
    /** Where the reviewer stopped last time, or null; see nav/place.ts. */
    place: () => call<unknown>("GET", "/api/place"),
    /** leaving: the request outlives the page. */
    setPlace: (p: Place, leaving = false) => call<void>("PUT", "/api/place", p, false, leaving),
    /** The declaration around a line, or null. */
    at: (path: string, line: number) => code<CodeSymbol | null>(`/api/at?path=${encodeURIComponent(path)}&line=${line}`),
    /** Whole pieces of syntax around a place or a selection. */
    fragment: (path: string, from: Spot, to: Spot) =>
      code<FragmentInfo>(`/api/fragment?path=${encodeURIComponent(path)}&line=${from.line}&col=${from.col}&toLine=${to.line}&toCol=${to.col}`),
    /** What names in a text stand for; unknown ones are left out. */
    names: (names: string[], near: Near) => call<Found>("POST", "/api/names", { names, near }),
    /** What the change was supposed to do, as the reviewer pasted it. */
    task: () => call<{ text: string }>("GET", "/api/task"),
    setTask: (text: string) => call<void>("PUT", "/api/task", { text }),
    /** Remembers how the reviewer has dealt with a note of the guide; "" brings it back. */
    finishHint: (hint: Hint, done: Done) => call<void>("PUT", "/api/hints/done", { hint, done }),
    rules: () => call<{ rules: Rule[]; drafts: RuleDraft[] }>("GET", "/api/rules"),
    ruleExample: () => call<{ code: string }>("GET", "/api/rules/example"),
    addRule: (code: string) => call<{ id: string }>("POST", "/api/rules", { code }),
    changeRule: (id: string, code: string) => call<{ id: string }>("PUT", `/api/rules/${id}`, { code }),
    restoreRule: (id: string) => call<{ id: string }>("POST", `/api/rules/${id}/restore`, {}),
    deleteRule: (id: string) => call<{ id: string }>("DELETE", `/api/rules/${id}`),
    acceptRule: (draft: string) => call<{ id: string }>("POST", `/api/rules/drafts/${draft}/accept`, {}),
    /** The changed functions, those to read first in front. */
    start: () => code<RatedFunction[]>("/api/start"),
    /** What entry points do differently; the answer comes once the base was analyzed, too. */
    input: () => code<Input>("/api/input"),
    behavior: () => code<Behavior>("/api/behavior"),
    /** Files that usually change together with those of the change. */
    companions: () => code<Companion[]>("/api/companions"),
    /** What the rules have found in the change. */
    markers: () => code<{ kinds: MarkerKind[]; markers: Marker[] }>("/api/markers"),
    /** Kinds that are not shown, in all reviews. */
    setMarkers: (off: string[]) => call<void>("PUT", "/api/markers", { off }),
    looks: () => call<Look[]>("GET", "/api/looks"),
    /** Adds a look of the user, or changes the one with its id. */
    saveLook: (l: Omit<Look, "own">) => call<Look[]>("PUT", "/api/looks", l),
    deleteLook: (id: string) => call<Look[]>("DELETE", `/api/looks/${encodeURIComponent(id)}`),
    /** Conversations with the guide; see guide/threads.ts. */
    threads: () => call<unknown>("GET", "/api/threads"),
    setThread: (t: Thread) => call<void>("PUT", `/api/threads/${encodeURIComponent(t.id)}`, t),
    deleteThread: (id: string) => call<void>("DELETE", `/api/threads/${encodeURIComponent(id)}`),
    /** The files a path in an answer may stand for. */
    guideFiles: (path: string) => code<string[]>(`/api/guide/file?path=${encodeURIComponent(path)}`),
    /** Who answers questions of a kind with the settings of now. */
    who: (kind: GuideQuestion["kind"]) => call<Answerer>("GET", `/api/guide/who?kind=${kind}`),
    /** Asks the guide; events arrive while it answers. */
    ask: (q: GuideQuestion, on: (e: GuideEvent) => void, signal: AbortSignal) => {
      const run = async () => {
        const res = await fetch("/api/guide/ask", {
          method: "POST",
          headers: { "X-Rabbithole-Token": token, "Content-Type": "application/json" },
          body: JSON.stringify(q),
          signal,
        });
        if (!res.ok || !res.body) throw new ApiError(res.status, (await res.text()).trim() || res.statusText);
        await readEvents(res.body, on);
      };
      if (q.cachedOnly) return run(); // nobody is asked
      return turns.take(q.kind === "chat" || q.kind === "explain" ? "short" : "long", run, signal);
    },
    settings: () => call<SettingsInfo>("GET", "/api/settings"),
    setSettings: (s: { review: ReviewSettings; makeDefault: boolean }) => call<SettingsInfo>("PUT", "/api/settings", s),
    /** refresh: load the lists of models again, too. */
    providers: (refresh = false) => call<ProviderInfo[]>("GET", `/api/providers${refresh ? "?refresh=1" : ""}`),
    /** Asks a model for one word, which costs next to nothing. */
    checkModel: (m: ModelRef) => call<ModelCheck>("POST", `/api/providers/${encodeURIComponent(m.provider)}/check`, { model: m.id }),
    /** For every review. */
    setRetention: (provider: string, allowRetention: boolean) => call<void>("PUT", `/api/providers/${encodeURIComponent(provider)}`, { allowRetention }),
    /** The translated report; ask: the model translates what is missing, which costs tokens. */
    reportTranslation: (ask: boolean) => (ask ? turns.take("short", () => call<ReportTranslation>("POST", "/api/report/translation")) : call<ReportTranslation>("GET", "/api/report/translation")),
    reportMd: () => code<string>("/api/report.md", true),
  };
}
