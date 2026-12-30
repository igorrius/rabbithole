// Mirrors of the Go API JSON (internal/server, internal/diffparse, internal/store).
import type { Language } from "./languages";

export type Status = "added" | "deleted" | "modified" | "renamed" | "binary" | "mode";
export type LineKind = "ctx" | "add" | "del";

export interface Line {
  kind: LineKind;
  oldNo: number;
  newNo: number;
  text: string;
  noEol?: boolean;
}

export interface Hunk {
  id: string;
  header: string;
  oldStart: number;
  oldLines: number;
  newStart: number;
  newLines: number;
  lines: Line[];
}

export interface FileDiff {
  path: string;
  oldPath: string;
  newPath: string;
  status: Status;
  added: number;
  deleted: number;
  hunks: Hunk[];
  large: boolean;
}

export interface FileSummary {
  path: string;
  oldPath: string;
  newPath: string;
  status: Status;
  added: number;
  deleted: number;
  hunks: string[];
}

export interface Review {
  /** Of rabbithole: a release tag, or "dev". */
  version: string;
  baseRef: string;
  headRef: string;
  /** To the merge request, if it was opened by its link. */
  link?: string;
  /** What has the merge request: GitLab or GitHub. */
  service?: string;
  mergeBase: string;
  head: string;
  /** Changes that are not committed belong to the review, if there are any. */
  worktree: boolean;
  /** There are some: head is then known to rabbithole only, commit is what they are on top of. */
  uncommitted: boolean;
  commit: string;
  warnings: string[];
  files: FileSummary[];
  /** Languages whose code is analyzed. */
  languages: Language[];
}

export type CommentKind = "question" | "remark" | "blocker" | "note";
export const COMMENT_KINDS: CommentKind[] = ["question", "remark", "blocker", "note"];
export type Side = "old" | "new";

/** An entry point a module has found. */
export interface FoundEntry {
  kind: string;
  tag: string;
  label: string;
  /** Where it is registered. */
  site: Location;
  /** What runs. */
  handler: CodeSymbol | null;
  /** The change is reached from it, so it is among the routes. */
  leads: boolean;
}

/** Something that finds entry points of one kind. */
export interface ModuleInfo {
  id: string;
  name: string;
  tag: string;
  description: string;
  libraries: string[];
  /** By the settings. */
  on: boolean;
  /** It took part in this analysis. */
  used: boolean;
  looksFor: string[];
  found: FoundEntry[];
  total: number;
  /** How many of them have a route to the change. */
  leads: number;
  unseen: { kind: string; tag: string; label: string; site: Location }[];
  /** Why it did not finish in this review. */
  failed?: string;
  /** Set for modules of the user. */
  own?: { version: number; by: string; changedAt: string; code: string; previous: boolean; problem?: string };
}

/** A module the guide has written and proposes. */
export interface ModuleDraft {
  id: string;
  /** The module it is a new version of, or "". */
  module: string;
  was?: string;
  code: string;
  by: string;
  found: { info: { name: string; tag: string; description: string }; places: FoundEntry[]; total: number; leads: number; unseen: ModuleInfo["unseen"] };
}

/** What is known about newer releases of rabbithole, and how far an update is. */
export interface UpdateState {
  version: string;
  /** A newer release, or "". */
  latest: string;
  stage: "" | "installing" | "restarting";
  percent: number;
  error?: string;
}

/** New commits in the repository, or changed files. */
export interface News {
  /** Commit of the review that is served. */
  head: string;
  /** files: no commit is new, but files that are not committed have changed. */
  next: { head: string; commits: string[]; total: number; files: boolean; ready: boolean } | null;
}

export interface CommentCheck {
  status: "fixed" | "partly" | "open" | "gone";
  reason: string;
  by: "guide" | "reviewer";
}

export interface Comment {
  id: number;
  headSha: string;
  path: string;
  side: Side;
  line: number;
  hunkId: string;
  kind: CommentKind;
  body: string;
  createdAt: string;
  updatedAt: string;
  /** The line it is about has changed since. */
  outdated: boolean;
  /** The file it was written in, if its function is in another one now. */
  movedFrom?: string;
  /** The name its function had then, if it has another one now. */
  renamedFrom?: string;
  /** Confirmed by the reviewer: nothing is left to do. */
  settled: boolean;
  /** What is known about it for the current head. */
  check: CommentCheck | null;
  /** Where it is in the merge request; changed: edited here since. */
  sent?: { link: string; changed: boolean };
}

/** What people have written about one place of the merge request, or about all of it. */
export interface Discussion {
  id: string;
  /** Empty for a general one. */
  path: string;
  side: Side;
  /** 0 if there is no line for it. */
  line: number;
  outdated: boolean;
  /** The file it was written in, if its function is in another one now. */
  movedFrom?: string;
  /** The name its function had then, if it has another one now. */
  renamedFrom?: string;
  resolved: boolean;
  /** It can be resolved, and opened again. */
  resolvable: boolean;
  /** The comment of this review it began with. */
  comment?: number;
  /** What the guide says about it for this commit. */
  check?: CommentCheck;
  /** The first message and the replies. */
  notes: DiscussionNote[];
}

export interface DiscussionNote {
  author: string;
  body: string;
  createdAt: string;
  link: string;
}

/** A comment as it would be in the merge request. */
export interface Outgoing {
  id: number;
  body: string;
  /** Its line is not in the diff. */
  general: boolean;
  /** The version of the comment this is the text of. */
  updatedAt: string;
  /** What the merge request says now, if the comment was edited here after it was sent; sending replaces that. */
  there?: string;
  /** Why such a comment cannot be updated. */
  problem?: string;
}

export interface SendResult {
  id: number;
  link?: string;
  /** It was there before, and says the new text now. */
  updated?: boolean;
  error?: string;
}

export interface NewComment {
  path: string;
  side: Side;
  line: number;
  hunkId: string;
  kind: CommentKind;
  body: string;
}

// Code analysis (internal/analyzer, internal/routes, internal/server/analysis.go).

export interface Location {
  path: string;
  line: number;
  col: number;
  startLine?: number;
  endLine?: number;
  external?: boolean;
}

export type SymbolKind = "func" | "method" | "type" | "var" | "const" | "handler" | "field" | "local" | "package";

export interface CodeSymbol {
  id: string;
  name: string;
  pkg: string;
  signature: string;
  kind: SymbolKind;
  loc: Location;
  test?: boolean;
}

export interface Definition extends CodeSymbol {
  /** The type behind a type alias. */
  alias?: CodeSymbol;
}

export type Change = "added" | "modified" | "deleted";
export type EdgeKind = "call" | "dynamic" | "ref" | "use";

export interface LinkedSymbol {
  from: string;
  to: string;
  kind: EdgeKind;
  site: Location;
  symbol: CodeSymbol;
}

export interface SymbolContext {
  symbol: CodeSymbol;
  change: Change;
  callers: LinkedSymbol[];
  callersTotal: number;
  calls: LinkedSymbol[];
  /** Functions a new one looks like. */
  similar: { symbol: CodeSymbol; score: number }[];
}

/** Something the rules look for in a change. */
export interface MarkerKind {
  id: string;
  name: string;
  about: string;
  on: boolean;
  /** A rule of the user. */
  own?: boolean;
  /** Why it has not run here. */
  failed?: string;
}

/** A place in the change that is easily overlooked, found by rules. */
export interface Marker {
  id: string;
  /** ID of a MarkerKind. */
  kind: string;
  path: string;
  /** On the new side. */
  line: number;
  /** "" on an unchanged line. */
  hunkId: string;
  text: string;
  /** Code outside the change that uses what has changed: the first places of total. */
  places: LinkedSymbol[];
  total: number;
  done?: Hint["done"];
}

/** A changed function with its place in the order to read. */
export interface RatedFunction extends CodeSymbol {
  change: Change;
  hunkIds: string[];
  level: "high" | "medium" | "low";
  /** Why it is there, the weightiest first. */
  reasons: string[];
}

/** An agreement of the team, as a program. */
export interface Rule {
  id: string;
  name: string;
  description: string;
  version: number;
  by: string;
  changedAt: string;
  code: string;
  previous: boolean;
  problem?: string;
}

export interface RulePlace {
  path: string;
  line: number;
  text: string;
}

/** A rule the guide has written and proposes. */
export interface RuleDraft {
  id: string;
  /** The rule it is a new version of, or "". */
  rule: string;
  was?: string;
  code: string;
  by: string;
  /** places are those of the change, all the number in the whole code with a few examples. */
  found: { info: { name: string; description: string }; places: RulePlace[]; all: number; examples: RulePlace[] };
}

/** Something code does outside of the program, such as "writes orders". */
export interface Effect {
  kind: string;
  text: string;
  /** The function that does it, and the line. */
  at: CodeSymbol;
  line: number;
}

/** An entry point that does something else than before the change. */
export interface BehaviorRoute {
  entry: { symbol: string; kind: string; tag: string; label: string; site: Location };
  status: "changed" | "new" | "gone";
  gained: Effect[];
  /** Places are those of the base. */
  lost: Effect[];
}

export interface Behavior {
  routes: BehaviorRoute[];
  partial: boolean;
  /** False if there was nothing to compare: no code, or its calls are not known. */
  compared: boolean;
}

/** A line in a function. */
export interface InputStep {
  symbol: CodeSymbol;
  line: number;
}

/** Something a client sends, and where it goes. */
export interface InputValue {
  /** As the client calls it, "" for all of what was sent. */
  name: string;
  /** "number", "date" and the like, for what cannot be any text. */
  kind?: string;
  /** A tag of its field says what is allowed. */
  ruled?: boolean;
  /** weak: it only tells whether there is something. */
  checks: (InputStep & { text: string; weak?: boolean })[];
  ends: InputEnd[];
}

export interface InputEnd {
  /** What the statement does: "writes orders". */
  sql: string;
  /** The value is a part of the statement itself. */
  text?: boolean;
  steps: InputStep[];
}

/** Where values from requests go, as far as the change is on their way. */
export interface Input {
  routes: { entries: BehaviorRoute["entry"][]; values: InputValue[] }[];
  /** False if no language of the change can tell. */
  known: boolean;
  partial: boolean;
}

/** A file that usually changes with one of the change, but has not this time. */
export interface Companion {
  path: string;
  /** The changed file; in together of its of earlier changes path changed too. */
  with: string;
  together: number;
  of: number;
}

/** A line where an entry point is registered, or the function it runs. */
export interface EntryMark {
  kind: string;
  tag: string;
  label: string;
  line: number;
  at: "site" | "handler";
  symbol: CodeSymbol;
  site?: Location;
}

/** The source of a declaration. */
export interface Block {
  symbol: CodeSymbol;
  text: string;
  /** Documentation of library code; elsewhere it is in the text. */
  doc?: string;
}

/** A name in a file; columns are 1-based bytes, end is exclusive. */
export interface NameSpan {
  line: number;
  col: number;
  end: number;
}

/** A type of the file implements an interface everyone knows, such as error. */
export interface Implements {
  line: number;
  type: string;
  interface: string;
  /** What the interface asks for, one per line. */
  methods: string;
}

/** An interface of the file, or a method of one, with what implements it. */
export interface ImplementedMark {
  symbol: CodeSymbol;
  /** The one most likely looked for, of total. */
  first: CodeSymbol;
  total: number;
  /** All of them are in tests. */
  tests: boolean;
}

export interface Implementations {
  symbols: CodeSymbol[];
  /** Why it cannot be told whether there are any. */
  unknown?: string;
}

export interface FileContext {
  symbols: SymbolContext[];
  entries?: EntryMark[];
  implements?: Implements[];
  implemented?: ImplementedMark[];
}

export interface Analysis {
  state: "off" | "running" | "ready" | "failed";
  stage: string;
  /** Out of total, for stages that count. */
  done: number;
  total: number;
  /** Unix milliseconds, 0 when nothing has started. */
  startedAt: number;
  tookMs: number;
  /** The index was saved by an earlier launch. */
  cached: boolean;
  /** "structure": no more than declarations is known of the languages of the change. */
  mode: "" | "full" | "partial" | "ast" | "structure";
  /** Languages of the change, by ID. */
  languages: { id: string; mode: string; error?: string }[];
  /** kind is not there for code that does not compile and the like. */
  problems: { package: string; message: string; kind?: "calls" | "libraries" | "program" }[];
  /** Places that register a handler which could not be found. */
  unseen: { kind: string; tag: string; label: string; site: Location }[];
  error: string;
}

export interface Usages {
  locations: (Location & { text: string })[];
  total: number;
}

export interface RouteNode {
  symbol: CodeSymbol;
  change?: Change;
  hunkIds?: string[];
  site: Location;
  via?: EdgeKind;
  /** Conditions of the call, such as "if err != nil". */
  when?: string;
  repeat?: boolean;
  children?: RouteNode[];
}

export interface Route {
  entry: { symbol: string; /** ID of a module, or main, exported, test, unreached. */ kind: string; tag: string; label: string; site: Location };
  root: RouteNode;
}

export interface ChangedSymbol extends CodeSymbol {
  change: Change;
  hunkIds: string[];
}

export interface RouteTree {
  routes: Route[];
  tests: Route[];
  deleted: ChangedSymbol[];
  /** Changed code in languages whose calls are not known, so nothing can lead to it. */
  apart: ChangedSymbol[];
  hiddenEntries: number;
  hiddenTests: number;
  truncated: boolean;
  testsTruncated: boolean;
}

// Settings (internal/server/settings.go, internal/guide).

export interface ReviewSettings {
  provider: string;
  /** Thorough, for the change as a whole. */
  model: string;
  /** Of fastModel; empty when that is the same model. */
  fastProvider: string;
  /** For questions while reading; empty or "same": the same model. */
  fastModel: string;
  explainLanguage: string;
  reportLanguage: string;
}

export interface SettingsInfo {
  /** Chosen for this review; empty fields follow the defaults. */
  review: ReviewSettings;
  defaults: ReviewSettings;
  effective: ReviewSettings;
  languages: string[];
  /** Chosen lately in any review, the latest first. */
  recent: ModelRef[];
}

export interface ModelRef {
  provider: string;
  id: string;
}

export interface ModelInfo {
  id: string;
  name: string;
  /** Tokens it can keep in mind, if known. */
  context?: number;
  /** US dollars for a million tokens, if known. */
  price?: { input: number; output: number };
  /** A subscription covers it. */
  subscription?: boolean;
}

/** What a model has answered to a short question; problem: as in GuideEvent, empty if all is well. */
export interface ModelCheck {
  problem: string;
  detail: string;
  tookMs: number;
  cost: number;
}

export interface ProviderInfo {
  id: string;
  name: string;
  models: ModelInfo[];
  /** Why models are missing or old. */
  modelsError?: string;
  /** Tried less than Claude. */
  experimental?: boolean;
  /** Whether services may keep the data; missing if the provider has no such choice. */
  allowRetention?: boolean;
  /** A check shows whether a model can use tools, so one is checked as soon as it is chosen. */
  triesTools?: boolean;
  /** program: what is behind the provider, such as Claude Code. */
  status: { program: string; version: string; problem: "" | "not-set-up" | "not-installed" | "signed-out" | "unknown"; detail: string; fix: string };
}

// The AI guide (internal/guidance, internal/server/guide.go).

export interface GuideMessage {
  role: "user" | "guide";
  text: string;
  /** What the answer has cost, in US dollars, if the provider tells it. */
  cost?: number;
}

export interface GuideQuestion {
  kind: "overview" | "explain" | "chat" | "task" | "look" | "module" | "rule";
  /** The subject of a look. */
  look?: string;
  symbol?: string;
  /** How the reviewer got here, from the entry point. */
  trail?: string[];
  path?: string;
  line?: number;
  /** The piece of code it is about, at path and line. */
  fragment?: { text: string; symbol?: string };
  messages?: GuideMessage[];
  /** The entry point module to change. */
  module?: string;
  /** Ignore the cached answer. */
  again?: boolean;
  /** Only an earlier answer, without spending anything. */
  cachedOnly?: boolean;
}

/** The report in the language of the settings. */
export interface ReportTranslation {
  /** "" if no language is set. */
  language: string;
  markdown: string;
  /** Comments by ID; those not translated yet are as written. */
  bodies: Record<number, string>;
  missing: number;
  problem?: string;
  detail?: string;
}

/** A place in the change the guide asks to look at. */
export interface Hint {
  id: string;
  path: string;
  /** On the new side. */
  line: number;
  hunkId: string;
  /** marker: not from the guide, see Marker. */
  kind: "security" | "risk" | "question" | "marker";
  text: string;
  /** The name of the look that has found it; absent for the overview. */
  look?: string;
  /** How the reviewer has dealt with it, also with one that said the same before. */
  done?: "dismissed" | "commented";
}

/** A subject the guide can look at more closely. */
export interface Look {
  id: string;
  name: string;
  text: string;
  own: boolean;
}

/** Who answers; empty names if nobody can. */
export interface Answerer {
  provider: string;
  model: string;
}

/** What the guide does not get of a conversation that is too long: count messages after the first ones. */
export interface LeftOut {
  after: number;
  count: number;
}

export interface GuideEvent {
  kind: "by" | "text" | "tool" | "cost" | "done" | "none" | "error";
  by?: Answerer;
  /** Comes with by. */
  leftOut?: LeftOut;
  hints?: Hint[];
  /** What has changed since this earlier answer was made, except the code. */
  outdated?: string[];
  text?: string;
  tool?: string;
  /** US dollars. */
  cost?: number;
  problem?: string;
}

// Programs of languages (internal/server/tools.go, internal/tools).

export interface FoundTool {
  path: string;
  version: string;
  /** "settings", "path" or "rabbithole". */
  from: string;
}

export interface LanguageTool {
  language: string;
  tool: { id: string; name: string; command: string; version: string; runsProjectCode: boolean };
  found: FoundTool | null;
  /** Why one that is there cannot be used. */
  problem?: string;
  /** What would be downloaded; null if it cannot be installed on this computer. */
  package: { url: string; size: number } | null;
}
