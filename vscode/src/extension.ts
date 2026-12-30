import { homedir } from "node:os";
import { basename, dirname, join } from "node:path";
import * as vscode from "vscode";
import { fileIn, moved, pathIn, rootOf } from "./git";
import { ended, read, review } from "./page";
import { findProgram, INSTALL, startReview, TooOld, versionOf, type Running } from "./program";

interface Place {
  path: string;
  line: number;
}

/** A panel with a review in it. */
interface Review {
  root: string;
  range: string;
  panel: vscode.WebviewPanel;
  /** Missing after the program has ended. */
  running?: Running;
}

/** The one used last comes first. */
let reviews: Review[] = [];
/** Reviews that are being opened: a second press of the button waits for the first one. */
const starting = new Map<string, Promise<Review | null>>();
let log: vscode.OutputChannel;
let icon: vscode.Uri;

export function activate(context: vscode.ExtensionContext): void {
  log = vscode.window.createOutputChannel("rabbithole");
  icon = vscode.Uri.joinPath(context.extensionUri, "icon.png");
  const command = (name: string, f: () => Promise<unknown> | void) => vscode.commands.registerCommand(`rabbithole.${name}`, f);
  context.subscriptions.push(
    log,
    command("reviewBranch", () => reviewBranch()),
    command("review", ask),
    command("show", showLine),
    command("log", () => log.show()),
  );
}

export async function deactivate(): Promise<void> {
  await Promise.all(reviews.map((r) => r.running?.stop()));
}

async function reviewBranch(): Promise<void> {
  const root = await repository();
  if (root) await open(root, "");
}

async function ask(): Promise<void> {
  const root = await repository();
  if (!root) return;
  const range = await vscode.window.showInputBox({
    title: "What to review",
    prompt: "A range, a commit, or a link to a merge or pull request. Empty: this branch and what is not committed.",
    placeHolder: "feature/x, main..feature/x, 1a2b3c4, https://github.com/team/shop/pull/42",
    ignoreFocusOut: true,
  });
  if (range !== undefined) await open(root, range.trim());
}

/** The repository of the file in the editor, or of the workspace; asks if there are several. */
async function repository(): Promise<string | null> {
  const file = vscode.window.activeTextEditor?.document.uri;
  if (file?.scheme === "file") {
    const root = await rootOf(dirname(file.fsPath));
    if (root) return root;
  }
  const folders = vscode.workspace.workspaceFolders?.filter((f) => f.uri.scheme === "file") ?? [];
  const found = await Promise.all(folders.map((f) => rootOf(f.uri.fsPath)));
  const roots = [...new Set(found.filter((r) => r !== null))];
  if (roots.length === 0) {
    void vscode.window.showErrorMessage("rabbithole reviews changes in git, and there is no git repository here.");
    return null;
  }
  if (roots.length === 1) return roots[0];
  const picked = await vscode.window.showQuickPick(roots.map((r) => ({ label: basename(r), description: r })), { title: "Which repository to review" });
  return picked?.description ?? null;
}

/** Shows the review of a range; the one that is open already, if there is one. */
function open(root: string, range: string): Promise<Review | null> {
  const have = reviews.find((r) => r.root === root && r.range === range && r.running);
  if (have) {
    have.panel.reveal();
    return Promise.resolve(have);
  }
  const key = JSON.stringify([root, range]);
  let started = starting.get(key);
  if (!started) {
    started = start(root, range).finally(() => starting.delete(key));
    starting.set(key, started);
  }
  return started;
}

async function start(root: string, range: string, into?: Review): Promise<Review | null> {
  const exe = await program();
  if (!exe) return null;
  let r = into;
  let over = "";
  try {
    const running = await vscode.window.withProgress({ location: vscode.ProgressLocation.Notification, title: "rabbithole", cancellable: true }, (progress, cancel) => {
      const abort = new AbortController();
      cancel.onCancellationRequested(() => abort.abort());
      return startReview(exe, root, range, {
        log: (s) => log.append(s),
        progress: (message) => progress.report({ message }),
        ended: (why) => {
          over = why;
          if (r) stopped(r, why);
        },
        aborted: abort.signal,
      }).catch((e: unknown) => {
        if (abort.signal.aborted) return null;
        throw e;
      });
    });
    if (!running) return null;
    // The same address, unless the editor is connected to another computer.
    const url = (await vscode.env.asExternalUri(vscode.Uri.parse(running.url))).toString(true);
    if (into && !reviews.includes(into)) {
      await running.stop(); // its panel was closed meanwhile
      return null;
    }
    r ??= panel(root, range);
    r.running = running;
    r.panel.webview.html = review(url);
    if (over) stopped(r, over);
    return r;
  } catch (e) {
    void failed(e as Error);
    return null;
  }
}

function panel(root: string, range: string): Review {
  const p = vscode.window.createWebviewPanel("rabbithole.review", `Review: ${range ? short(range) : basename(root)}`, vscode.ViewColumn.Active, {
    enableScripts: true,
    localResourceRoots: [],
    retainContextWhenHidden: true, // coming back from the code is immediate
  });
  p.iconPath = icon;
  const r: Review = { root, range, panel: p };
  const use = () => (reviews = [r, ...reviews.filter((x) => x !== r)]);
  use();
  known();
  p.onDidChangeViewState(() => p.active && use());
  p.onDidDispose(() => {
    reviews = reviews.filter((x) => x !== r);
    known();
    setTimeout(() => void r.running?.stop(), 500); // the page saves its last changes when it is closed
  });
  p.webview.onDidReceiveMessage((data: unknown) => {
    const m = read(data);
    if (m?.rabbithole === "open") void openLine(r, m, m.head);
    else if (m?.rabbithole === "copy") void vscode.env.clipboard.writeText(m.text);
    else if (m?.rabbithole === "save") void save(m.name, m.text);
    else if (m?.rabbithole === "link") void openLink(m.url);
    else if (m?.rabbithole === "again") void start(root, range, r);
    else if (m?.rabbithole === "log") log.show();
  });
  return r;
}

/** As a string, which the editor takes too: a Uri would turn the %2F of a branch into a slash. */
const openLink = (url: string) => vscode.env.openExternal(url as unknown as vscode.Uri);

/** Saves the report where the user says. */
async function save(name: string, text: string): Promise<void> {
  const to = await vscode.window.showSaveDialog({ defaultUri: vscode.Uri.file(join(homedir(), basename(name))), filters: { Markdown: ["md"] } });
  if (!to) return;
  try {
    await vscode.workspace.fs.writeFile(to, Buffer.from(text));
  } catch (e) {
    void vscode.window.showErrorMessage(`The report could not be saved: ${(e as Error).message}`);
  }
}

/** Tells the menus whether there is a review to go to. */
const known = () => void vscode.commands.executeCommand("setContext", "rabbithole.open", reviews.length > 0);

/** What a range is called in the title of a tab. */
const short = (range: string) => range.replace(/^https?:\/\/[^/]+\//, "").replace("/-/merge_requests/", "!").replace("/pull/", "#");

function stopped(r: Review, why: string): void {
  r.running = undefined;
  if (reviews.includes(r)) r.panel.webview.html = ended(why);
}

/** Opens a line of the commit under review in the working copy. */
async function openLine(r: Review, { path, line }: Place, head: string): Promise<void> {
  const file = await fileIn(r.root, path);
  try {
    if (!file) throw new Error("outside of the repository");
    const doc = await vscode.workspace.openTextDocument(vscode.Uri.file(file));
    const { alternates } = line > 0 && r.running ? await versionOf(r.running.url) : { alternates: "" };
    const at = line > 0 ? Math.min(await moved(r.root, head, path, line, false, alternates), doc.lineCount) - 1 : 0;
    await vscode.window.showTextDocument(doc, { viewColumn: r.panel.viewColumn, selection: new vscode.Range(at, 0, at, 0) });
  } catch {
    void vscode.window.showWarningMessage(`${path} cannot be opened: it may be missing in your working copy, which can be of another commit than the review.`);
  }
}

/** Shows the line of the editor in the review, and starts one if there is none. */
async function showLine(): Promise<void> {
  const editor = vscode.window.activeTextEditor;
  if (editor?.document.uri.scheme !== "file") return;
  const file = editor.document.uri.fsPath;
  const root = await rootOf(dirname(file));
  const path = root && (await pathIn(root, file));
  if (!root || !path) return void vscode.window.showErrorMessage("This file is not in a git repository.");
  const line = editor.selection.active.line + 1;
  const r = reviews.find((r) => r.root === root && r.running) ?? (await open(root, ""));
  if (!r?.running) return;
  const { head, alternates } = await versionOf(r.running.url);
  const at = await moved(root, head, path, line, true, alternates);
  r.panel.reveal();
  await r.panel.webview.postMessage({ rabbithole: "show", path, line: at });
}

async function program(): Promise<string | null> {
  const setting = vscode.workspace.getConfiguration("rabbithole").get<string>("path", "");
  const exe = await findProgram(setting);
  if (exe) return exe;
  if (setting.trim()) {
    const choice = await vscode.window.showErrorMessage(`There is no program at ${setting}.`, "Open the Setting");
    if (choice) await vscode.commands.executeCommand("workbench.action.openSettings", "rabbithole.path");
    return null;
  }
  const choice = await vscode.window.showErrorMessage("The rabbithole program is not installed.", "Install", "How It Works");
  if (choice === "Install") inTerminal(INSTALL);
  else if (choice) await vscode.env.openExternal(vscode.Uri.parse("https://github.com/igorrius/rabbithole#quick-start"));
  return null;
}

async function failed(e: Error): Promise<void> {
  log.appendLine(String(e.message));
  if (e instanceof TooOld) {
    const choice = await vscode.window.showErrorMessage(e.message, "Update");
    const exe = choice && (await findProgram(vscode.workspace.getConfiguration("rabbithole").get<string>("path", "")));
    if (exe) inTerminal(`"${exe}" update`);
    return;
  }
  if (await vscode.window.showErrorMessage(`rabbithole: ${e.message}`, "Show the Log")) log.show();
}

/** Writes a command into a terminal; Enter is left to the user. */
function inTerminal(text: string): void {
  const t = vscode.window.createTerminal("rabbithole");
  t.show();
  t.sendText(text, false);
}
