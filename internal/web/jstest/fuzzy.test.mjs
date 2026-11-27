// Tests for static/fuzzy.js. Run with: node --test "internal/web/jstest/*.test.mjs"
import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { match, search, segments, sameName } = require("../static/fuzzy.js");

const names = ["Mjölk", "Havremjölk", "Smör", "Mjöl", "Ost", "Ostbågar", "Kaffe", "Kanelbullar"];
const found = (query) => search(query, names, 10).map((r) => r.item);

test("requires every query character in order", () => {
  assert.equal(match("xyz", "Mjölk"), null);
  assert.equal(match("klm", "Mjölk"), null);
  assert.notEqual(match("mlk", "Mjölk"), null);
});

test("ignores case, diacritics and spaces", () => {
  assert.deepEqual(found("MJOLK"), ["Mjölk", "Havremjölk"]);
  assert.deepEqual(found("ost bag"), ["Ostbågar"]);
});

test("prefers prefixes and word starts", () => {
  assert.deepEqual(found("mj").slice(0, 2), ["Mjöl", "Mjölk"]);
  assert.equal(found("ost")[0], "Ost");
  assert.equal(found("kb")[0], "Kanelbullar");
});

test("uses the item order to break ties", () => {
  assert.deepEqual(search("a", ["Bab", "Cac"], 10).map((r) => r.item), ["Bab", "Cac"]);
});

test("limits the number of results", () => {
  assert.equal(search("a", names, 2).length, 2);
});

test("reports matched indices for highlighting", () => {
  const m = match("hmj", "Havremjölk");
  assert.deepEqual(m.indices, [0, 5, 6]);
  assert.deepEqual(segments("Havremjölk", m.indices), [
    { text: "H", hit: true },
    { text: "avre", hit: false },
    { text: "mj", hit: true },
    { text: "ölk", hit: false },
  ]);
});

test("matches decomposed characters against the original string", () => {
  const decomposed = "Mjölk"; // "ö" written as "o" + combining diaeresis
  const [r] = search("mjolk", [decomposed], 1);
  assert.equal(r.item, "Mjölk"); // returned in composed form
  assert.deepEqual(segments(r.item, r.indices).map((s) => s.hit), [true]);
});

test("compares names ignoring case and diacritics", () => {
  assert.ok(sameName("mjölk ", "Mjölk"));
  assert.ok(!sameName("Mjöl", "Mjölk"));
});
