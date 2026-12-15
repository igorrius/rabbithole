import { COMMENT_KINDS, type Comment, type CommentKind } from "../types";

const ORDER: CommentKind[] = ["blocker", "question", "remark", "note"];

/** The comments of the report in its order; settled ones are not part of it. */
export function inReport(comments: Comment[]): Comment[] {
  return comments
    .filter((c) => !c.settled && COMMENT_KINDS.includes(c.kind))
    .sort((a, b) => ORDER.indexOf(a.kind) - ORDER.indexOf(b.kind) || (a.path < b.path ? -1 : a.path > b.path ? 1 : a.line - b.line));
}

/** One comment as a GitLab note; body is its text in the wanted language. */
export function gitlabText(c: Comment, body: string): string {
  return `**${c.kind}** \`${c.path}:${c.line}\`\n\n${body.trim()}\n`;
}
