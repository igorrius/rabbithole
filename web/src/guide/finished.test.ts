import { describe, expect, it } from "vitest";
import type { Hint } from "../types";
import { dismissed, toDo, withClicks, type Done } from "./finished";

const h = (id: string, done?: Hint["done"]): Hint => ({ id, path: "a.go", line: 1, hunkId: "h", kind: "risk", text: "x", done });
const ids = (l: Hint[]) => l.map((x) => x.id);

describe("notes dealt with", () => {
  const all = [h("a"), h("b", "dismissed"), h("c", "commented"), h("d", "dismissed"), h("e")];
  it("are known from the server", () => {
    expect([ids(toDo(all)), ids(dismissed(all))]).toEqual([["a", "e"], ["b", "d"]]);
  });
  it("follow the clicks at once", () => {
    const now = withClicks(all, new Map<string, Done>([["a", "dismissed"], ["d", ""], ["e", "commented"]]));
    expect([ids(toDo(now)), ids(dismissed(now))]).toEqual([["d"], ["a", "b"]]);
  });
});
