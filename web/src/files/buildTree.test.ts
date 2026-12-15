import { describe, expect, it } from "vitest";
import { above, buildTree, type TreeNode } from "./buildTree";

const names = (nodes: TreeNode[]) => nodes.map((n) => n.name);

describe("buildTree", () => {
  it("puts folders first and collapses single-child folder chains", () => {
    const tree = buildTree(["a/b/c.go", "a/b/d.go", "x.go"]);
    expect(names(tree)).toEqual(["a/b", "x.go"]);
    expect(tree[0].kind).toBe("dir");
    expect(names(tree[0].children)).toEqual(["c.go", "d.go"]);
    expect(tree[0].children[0].path).toBe("a/b/c.go");
    expect(tree[1].kind).toBe("file");
  });

  it("does not collapse a folder that has files and folders", () => {
    const tree = buildTree(["a/z.go", "a/b/c.go"]);
    expect(names(tree)).toEqual(["a"]);
    expect(names(tree[0].children)).toEqual(["b", "z.go"]);
  });

  it("sorts files alphabetically within a folder", () => {
    expect(names(buildTree(["b.go", "a.go"]))).toEqual(["a.go", "b.go"]);
  });
});

describe("above", () => {
  it("lists every folder a file is in, as the tree names them", () => {
    expect(above("a/b/c.go")).toEqual(["a", "a/b"]);
    expect(above("x.go")).toEqual([]);
  });
});
