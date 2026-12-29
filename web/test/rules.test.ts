import assert from "node:assert/strict";
import { test } from "node:test";
import { type Marks, arrange, blend, due, returns, undone } from "../src/study/rules.ts";

const at = (d: number, h = 0, m = 0) => new Date(2026, 11, d, h, m).toISOString();
const time = (d: number, h = 0, m = 0) => new Date(2026, 11, d, h, m).getTime();

test("a wrong answer comes back on the third morning, however late it was given", () => {
  assert.equal(returns(at(1, 0, 5)), time(4));
  assert.equal(returns(at(1, 23, 55)), time(4));
  const marks: Marks = { knots: { state: "wrong", misses: 1, at: at(1, 23, 55) } };
  assert.deepEqual(due(marks, time(3, 23, 59)), { ids: [], later: 1, next: time(4) });
  assert.deepEqual(due(marks, time(4)), { ids: ["knots"], later: 0, next: undefined });
});

test("it comes back across the end of a month and a year", () => {
  assert.equal(returns(new Date(2026, 11, 30, 18).toISOString()), new Date(2027, 0, 2).getTime());
});

test("only wrong answers come back, the longest waiting first", () => {
  const marks: Marks = {
    b: { state: "wrong", at: at(2) }, a: { state: "wrong", at: at(1) }, right: { state: "right", misses: 2, at: at(1) }, seen: { state: "read", at: at(1) }, kept: { saved: true }, soon: { state: "wrong", at: at(9) },
  };
  assert.deepEqual(due(marks, time(10)), { ids: ["a", "b"], later: 1, next: time(12) });
});

test("what's done goes to the end and a wrong answer doesn't", () => {
  const marks: Marks = { a: { state: "right" }, b: { state: "read" }, c: { state: "wrong", at: at(1) }, d: { saved: true } };
  assert.deepEqual(arrange(["a", "b", "c", "d", "e"], marks), ["c", "d", "e", "a", "b"]);
  assert.deepEqual(undone(["a", "b", "c", "d", "e"], marks), ["c", "d", "e"]);
});

test("one in three is a study post, and nothing is lost or shown twice", () => {
  const study = Array.from({ length: 4 }, (_, i) => `s${i}`), feed = Array.from({ length: 20 }, (_, i) => `f${i}`);
  const got = blend(study, feed);
  assert.deepEqual(got.slice(0, 7).map((c) => c.id), ["s0", "f0", "f1", "s1", "f2", "f3", "s2"]);
  assert.deepEqual(got.map((c) => c.id).sort(), [...study, ...feed].sort());
  for (const c of got) assert.equal(c.study, c.id.startsWith("s"));
});

test("what's already on screen stays in its place when more of the feed comes in", () => {
  const study = Array.from({ length: 42 }, (_, i) => `s${i}`), feed = Array.from({ length: 100 }, (_, i) => `f${i}`);
  let before = blend(study, [], true);
  for (const n of [20, 40, 60, 100]) {
    const after = blend(study, feed.slice(0, n), n < 100);
    assert.deepEqual(after.slice(0, before.length), before);
    before = after;
  }
  assert.equal(before.length, 142);
});

test("one side alone is fine", () => {
  assert.deepEqual(blend([], ["f"]), [{ id: "f", study: false }]);
  assert.deepEqual(blend(["s", "t"], []), [{ id: "s", study: true }, { id: "t", study: true }]);
  assert.deepEqual(blend([], []), []);
});
