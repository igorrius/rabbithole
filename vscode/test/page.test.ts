import assert from "node:assert/strict";
import { test } from "node:test";
import { ended, read, review } from "../src/page";

test("only the review may be shown in the panel", () => {
  const html = review("http://127.0.0.1:4000/?t=ab&x=1");
  assert.match(html, /frame-src http:\/\/127\.0\.0\.1:4000"/);
  assert.match(html, /src="http:\/\/127\.0\.0\.1:4000\/\?t=ab&#38;x=1"/);
});

test("a message of the program is text", () => assert.ok(!ended("<img src=x>").includes("<img")));

test("messages are checked", () => {
  assert.deepEqual(read({ rabbithole: "open", path: "a", line: 2, head: "h", more: 1 }), { rabbithole: "open", path: "a", line: 2, head: "h" });
  for (const m of [null, 1, {}, { rabbithole: "open", path: 1, line: 2, head: "" }, { rabbithole: "open", path: "a", line: "2", head: "" }, { rabbithole: "run" }, { rabbithole: "link", url: "command:x" }, { rabbithole: "copy" }]) assert.equal(read(m), null);
});
