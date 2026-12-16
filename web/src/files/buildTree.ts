import { isTest } from "../languages";

export interface TreeNode {
  name: string; // display name; collapsed chains show "a/b"
  path: string; // full path (file) or folder prefix
  kind: "dir" | "file";
  children: TreeNode[];
}

interface Dir {
  dirs: Map<string, Dir>;
  files: string[];
}

/** Builds a folder tree: folders first, alphabetical, single-child folder chains collapsed. */
export function buildTree(paths: string[]): TreeNode[] {
  const root: Dir = { dirs: new Map(), files: [] };
  for (const p of paths) {
    const parts = p.split("/");
    let d = root;
    for (const seg of parts.slice(0, -1)) {
      let next = d.dirs.get(seg);
      if (!next) {
        next = { dirs: new Map(), files: [] };
        d.dirs.set(seg, next);
      }
      d = next;
    }
    d.files.push(parts[parts.length - 1]);
  }
  return toNodes(root, "");
}

function toNodes(d: Dir, prefix: string): TreeNode[] {
  const dirs = [...d.dirs.keys()].sort().map((name) => {
    let sub = d.dirs.get(name)!;
    let label = name;
    let path = prefix + name;
    while (sub.files.length === 0 && sub.dirs.size === 1) {
      const [only, next] = [...sub.dirs.entries()][0];
      label += "/" + only;
      path += "/" + only;
      sub = next;
    }
    return { name: label, path, kind: "dir" as const, children: toNodes(sub, path + "/") };
  });
  const files = [...d.files].sort().map((name) => ({ name, path: prefix + name, kind: "file" as const, children: [] }));
  return [...dirs, ...files];
}

/** The folders a file is in, outermost first. A collapsed chain of folders in the tree has the path of the last one. */
export function above(path: string): string[] {
  const parts = path.split("/").slice(0, -1);
  return parts.map((_, i) => parts.slice(0, i + 1).join("/"));
}

/** The class of a row about a place in test code: it needs less attention. */
export const testClass = (path: string) => (isTest(path) ? " test-code" : "");
