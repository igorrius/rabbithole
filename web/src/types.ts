// Mirrors of the Go API JSON (internal/server, internal/diffparse, internal/store).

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
  baseRef: string;
  headRef: string;
  mergeBase: string;
  head: string;
  warnings: string[];
  files: FileSummary[];
}

export type CommentKind = "question" | "remark" | "blocker" | "note";
export const COMMENT_KINDS: CommentKind[] = ["question", "remark", "blocker", "note"];
export type Side = "old" | "new";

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
  outdated: boolean;
}

export interface NewComment {
  path: string;
  side: Side;
  line: number;
  hunkId: string;
  kind: CommentKind;
  body: string;
}
