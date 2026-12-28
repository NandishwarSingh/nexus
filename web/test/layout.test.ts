import assert from "node:assert/strict";
import { test } from "node:test";
import { type P, type Size, layout } from "../src/layout.ts";

const size = (n: number, from = 0): Size[] => Array.from({ length: n }, (_, i) => ({ id: `n${i + from}`, w: 60 + ((i * 37) % 120), h: 28 }));
const chain = (n: number) => Array.from({ length: n - 1 }, (_, i) => ({ a: `n${Math.floor(i / 3)}`, b: `n${i + 1}` }));
const overlaps = (ps: P[]) => ps.flatMap((a, i) => ps.slice(i + 1).filter((b) => Math.abs(a.x - b.x) < (a.w + b.w) / 2 && Math.abs(a.y - b.y) < (a.h + b.h) / 2).map((b) => `${a.id} on ${b.id}`));

test("no name lies on another", () => {
  assert.deepEqual(overlaps(Object.values(layout(size(80), chain(80)))), []);
});

test("what's on the map stays where it is when something is added", () => {
  const before = layout(size(40), chain(40));
  const after = layout([...size(40), ...size(6, 40)], chain(46), before);
  for (const p of Object.values(before)) assert.deepEqual([after[p.id].x, after[p.id].y], [p.x, p.y]);
  assert.equal(Object.keys(after).length, 46);
  assert.deepEqual(overlaps(Object.values(after)), []);
});

test("links to names that aren't shown are left out", () => {
  const map = layout(size(3), [{ a: "n0", b: "gone" }, { a: "n1", b: "n2" }]);
  assert.deepEqual(Object.keys(map).sort(), ["n0", "n1", "n2"]);
  for (const p of Object.values(map)) assert.ok(Number.isFinite(p.x) && Number.isFinite(p.y));
});

test("an empty map is fine", () => { assert.deepEqual(layout([], []), {}); });
