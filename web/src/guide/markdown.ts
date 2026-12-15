// The small part of Markdown the guide is asked to write, with places in the code as links.

export type Inline = { kind: "text" | "bold" | "code"; text: string } | { kind: "link"; text: string; path: string; line: number };
export type Block = { kind: "p" | "code"; text: string } | { kind: "list"; items: string[] };

const EXT = "(?:go|mod|sum|work|ts|tsx|js|jsx|css|html|md|ya?ml|json|toml|sql|proto|sh|txt|tmpl|tpl|graphql)";
// With a line any known file; without one only a path with directories. Not after "://", "/" or a word.
const PLACE = new RegExp(`(?<![\\w/.:@-])((?:[\\w@.+-]+/)*[\\w@.+-]+\\.${EXT})(?::(\\d+)(?:[-–]\\d+)?)?(?![\\w/])`, "g");

function places(text: string, kind: "text" | "bold" | "code"): Inline[] {
  const out: Inline[] = [];
  let at = 0;
  for (const m of text.matchAll(PLACE)) {
    if (!m[2] && !m[1].includes("/")) continue;
    if (m.index > at) out.push({ kind, text: text.slice(at, m.index) });
    out.push({ kind: "link", text: m[0], path: m[1], line: Number(m[2] ?? 0) });
    at = m.index + m[0].length;
  }
  if (at < text.length) out.push({ kind, text: text.slice(at) });
  return out;
}

export function inline(text: string): Inline[] {
  const out: Inline[] = [];
  let at = 0;
  for (const m of text.matchAll(/(?<!\w)\[([^\]\n]+)\]\(([^()\s]+)\)|`([^`]+)`|\*\*(.+?)\*\*/g)) {
    if (m.index > at) out.push(...places(text.slice(at, m.index), "text"));
    if (m[2] !== undefined) {
      const label = m[1].replace(/`|\*\*/g, "");
      const [to, ...more] = places(m[2], "text");
      // Only places in the code can be opened; any other address is shown, not followed.
      out.push(to.kind === "link" && more.length === 0 ? { ...to, text: label } : { kind: "text", text: `${label} (${m[2]})` });
    } else if (m[3] !== undefined) {
      const inside = places(m[3], "code");
      // Code that only mentions a path stays code.
      out.push(...(inside.length === 1 ? inside : [{ kind: "code" as const, text: m[3] }]));
    } else {
      // Every odd piece was between backticks.
      const pieces = m[4].split("`");
      const paired = pieces.length % 2 === 1;
      if (!paired) out.push(...places(m[4].replaceAll("`", ""), "bold"));
      else pieces.forEach((p, i) => p && out.push(...(i % 2 ? inline("`" + p + "`") : places(p, "bold"))));
    }
    at = m.index + m[0].length;
  }
  if (at < text.length) out.push(...places(text.slice(at), "text"));
  return out;
}

export function parse(text: string): Block[] {
  const out: Block[] = [];
  let code: string[] | null = null;
  let open = false; // whether the next line continues the last block
  for (const line of text.split("\n")) {
    if (line.trimStart().startsWith("```")) {
      if (code) out.push({ kind: "code", text: code.join("\n") });
      code = code ? null : [];
      open = false;
      continue;
    }
    if (code) {
      code.push(line);
      continue;
    }
    if (!line.trim()) {
      open = false;
      continue;
    }
    const last = out[out.length - 1];
    const item = line.match(/^\s*(?:[-*•]|\d+[.)])\s+(.*)$/);
    const head = line.match(/^#{1,6}\s+(.*)$/);
    if (item) {
      if (open && last?.kind === "list") last.items.push(item[1]);
      else out.push({ kind: "list", items: [item[1]] });
      open = true;
    } else if (head) {
      out.push({ kind: "p", text: `**${head[1].replaceAll("**", "")}**` });
      open = false;
    } else if (open && last?.kind === "list") last.items[last.items.length - 1] += " " + line.trim();
    else if (open && last?.kind === "p") last.text += " " + line.trim();
    else {
      out.push({ kind: "p", text: line.trim() });
      open = true;
    }
  }
  if (code) out.push({ kind: "code", text: code.join("\n") });
  return out;
}
