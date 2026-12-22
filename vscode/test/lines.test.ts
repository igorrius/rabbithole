import assert from "node:assert/strict";
import { test } from "node:test";
import { follow, hunks } from "../src/lines";

// Line 3 has become three lines, 10 and 11 are gone, two lines were added after 20.
const DIFF = `diff --git a/x b/x
--- a/x
+++ b/x
@@ -3 +3,3 @@ func
-c
+1
+2
+3
@@ -10,2 +11,0 @@
-j
-k
@@ -20,0 +21,2 @@
+a
+b
`;

test("lines are followed to the changed file", () => {
  const h = hunks(DIFF);
  const at = (l: number) => follow(h, l);
  assert.deepEqual([1, 3, 4, 9, 10, 11, 12, 20, 21].map(at), [1, 3, 6, 11, 11, 11, 12, 20, 23]);
});

test("and back", () => {
  const h = hunks(DIFF);
  const at = (l: number) => follow(h, l, true);
  assert.deepEqual([1, 3, 4, 5, 6, 11, 12, 20, 21, 22, 23].map(at), [1, 3, 3, 3, 4, 9, 12, 20, 20, 20, 21]);
});

test("without changes nothing moves", () => assert.equal(follow(hunks(""), 7), 7));

test("a file that has lost its first lines", () => assert.equal(follow(hunks("@@ -1,2 +0,0 @@\n-a\n-b\n"), 1), 1));
