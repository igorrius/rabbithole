import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Api } from "../api";
import { diffDoc, type DiffDoc } from "../diff/diffDoc";
import { expandDoc, wholeDoc, type LineRange } from "../diff/expand";
import { isLibrary } from "../nav/library";
import type { FileDiff, FileSummary, Review } from "../types";

export interface FileView {
  fd?: FileDiff;
  doc: DiffDoc | null;
  /** Why there is no document, if it is not just loading. */
  empty?: "large" | "no-text" | "binary" | "too-large";
}

/** Why there is no other way to look at a file than the one it has; "" if it can be shown whole. */
export function onlyOneView(f: FileSummary | undefined): string {
  if (!f || f.hunks.length === 0) return "This file has no changed lines: all of it is here already";
  if (f.status === "added") return "This file is new: all of it is here already";
  if (f.status === "deleted") return "This file was deleted: there is no new version of it";
  return "";
}

/**
 * Loads diffs and file contents on demand and builds the document of the
 * active file: its diff, or if whole is set, the new version from top to bottom.
 */
export function useFiles(api: Api, review: Review | null, active: string | null, onError: (e: unknown) => void, ready: boolean, whole: boolean) {
  const [diffs, setDiffs] = useState<Record<string, FileDiff>>({});
  const [contents, setContents] = useState<Record<string, string>>({});
  const [skipped, setSkipped] = useState<Record<string, "binary" | "large">>({});
  const [ranges, setRanges] = useState<Record<string, LineRange[]>>({});
  const requested = useRef(new Set<string>());
  const known = useRef(ready);
  known.current = ready;

  const once = useCallback(
    (key: string, load: () => Promise<void>) => {
      if (requested.current.has(key)) return;
      requested.current.add(key);
      load().catch((e) => {
        requested.current.delete(key); // allow another try
        onError(e);
      });
    },
    [onError],
  );

  const changed = useMemo(() => new Map(review?.files.map((f) => [f.path, f])), [review]);

  const loadContent = useCallback(
    (path: string) => (isLibrary(path) && !known.current ? undefined : once(`content:${path}`, () => api.content(path, "new").then(({ text, skipped }) => (skipped ? setSkipped((s) => ({ ...s, [path]: skipped })) : setContents((c) => ({ ...c, [path]: text })))))),
    [api, once],
  );

  /** Makes sure a file can be shown, with the given new-side lines visible. */
  const ensure = useCallback(
    (path: string, opts: { full?: boolean; ranges?: LineRange[] } = {}) => {
      const f = changed.get(path);
      if (!f) return loadContent(path);
      once(`diff:${path}${opts.full ? ":full" : ""}`, () => api.diff(path, opts.full).then((fd) => setDiffs((d) => ({ ...d, [path]: fd }))));
      const hasNewSide = f.status !== "deleted" && f.status !== "binary";
      if (!hasNewSide) return;
      if (f.hunks.length === 0) loadContent(path); // pure rename or mode change: show the file itself
      if (opts.ranges?.length) {
        loadContent(path);
        setRanges((r) => {
          const have = r[path] ?? [];
          const fresh = opts.ranges!.filter((n) => !have.some((h) => h.from <= n.from && n.to <= h.to));
          return fresh.length ? { ...r, [path]: [...have, ...fresh] } : r;
        });
      }
    },
    [api, changed, loadContent, once],
  );

  // Code of libraries is known once the analysis is ready, for example after a restart.
  useEffect(() => {
    if (ready && isLibrary(active)) loadContent(active!);
  }, [ready, active, loadContent]);

  const asWhole = whole && !!active && !onlyOneView(changed.get(active));
  useEffect(() => {
    if (asWhole) loadContent(active!);
  }, [asWhole, active, loadContent]);

  const fd = active ? diffs[active] : undefined;
  const content = active ? contents[active] : undefined;
  const visible = active ? ranges[active] : undefined;
  const isChanged = active ? changed.has(active) : false;

  const why = active ? skipped[active] : undefined;
  const view = useMemo<FileView>(() => {
    if (why && (!isChanged || fd?.hunks.length === 0)) return { fd, doc: null, empty: why === "binary" ? "binary" : "too-large" };
    if (!isChanged) return { doc: content === undefined ? null : expandDoc(null, content, []) };
    if (!fd) return { doc: null };
    if (fd.large) return { fd, doc: null, empty: "large" };
    if (fd.hunks.length === 0) {
      if (content !== undefined) return { fd, doc: expandDoc(null, content, []) };
      return { fd, doc: null, ...(fd.status === "renamed" || fd.status === "mode" ? {} : { empty: "no-text" as const }) };
    }
    if (asWhole && content !== undefined) return { fd, doc: wholeDoc(fd, content) };
    return { fd, doc: visible && content !== undefined ? expandDoc(fd, content, visible) : diffDoc(fd) };
  }, [why, isChanged, fd, content, visible, asWhole]);

  /** All of the file, the way it is shown now; null while its text is not loaded. */
  const all = useCallback(() => (view.doc?.whole ? view.doc : content === undefined ? null : expandDoc(fd?.hunks.length ? fd : null, content, [{ from: 1, to: Infinity }])), [view, fd, content]);

  return { view, ensure, all, tooLarge: !!why };
}
