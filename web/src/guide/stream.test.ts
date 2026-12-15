import { describe, expect, it } from "vitest";
import type { GuideEvent } from "../types";
import { readEvents } from "./stream";

const body = (...chunks: Uint8Array[]) => new ReadableStream<Uint8Array>({ start: (c) => (chunks.forEach((x) => c.enqueue(x)), c.close()) });
const bytes = (s: string) => new TextEncoder().encode(s);

describe("readEvents", () => {
  it("puts events together from any pieces, also inside a character", async () => {
    const all = bytes('data: {"kind":"text","text":"Привіт"}\n\ndata: {"kind":"done","text":"ї"}\n\n');
    for (const size of [1, 7, 1000]) {
      const chunks = [];
      for (let i = 0; i < all.length; i += size) chunks.push(all.slice(i, i + size));
      const got: GuideEvent[] = [];
      await readEvents(body(...chunks), (e) => got.push(e));
      expect(got).toEqual([{ kind: "text", text: "Привіт" }, { kind: "done", text: "ї" }]);
    }
  });
});
