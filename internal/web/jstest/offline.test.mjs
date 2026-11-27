// Tests for static/offline.js. Run with: node --test "internal/web/jstest/*.test.mjs"
import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { enqueue, pending, flush, KEY } = require("../static/offline.js");

function memoryStorage() {
  const data = new Map();
  return {
    getItem: (k) => (data.has(k) ? data.get(k) : null),
    setItem: (k, v) => data.set(k, String(v)),
    removeItem: (k) => data.delete(k),
    raw: () => data.get(KEY),
  };
}

test("queues check-offs in order", () => {
  const s = memoryStorage();
  assert.equal(enqueue(s, "/lists/1/items/2/check"), 1);
  assert.equal(enqueue(s, "/lists/1/items/3/check"), 2);
  assert.equal(pending(s), 2);
});

test("checking and unchecking the same item cancels out", () => {
  const s = memoryStorage();
  enqueue(s, "/lists/1/items/2/check");
  assert.equal(enqueue(s, "/lists/1/items/2/uncheck"), 0);
  assert.equal(s.raw(), undefined); // nothing left in storage
});

test("only accepts same-origin check-off paths", () => {
  const s = memoryStorage();
  for (const bad of ["https://evil.example.com/lists/1/items/2/check", "/lists/1/delete", "/lists/1/items/2/check?x=1"]) {
    assert.throws(() => enqueue(s, bad));
  }
  assert.equal(pending(s), 0);
});

test("flush sends in order and stops when the connection is gone", async () => {
  const s = memoryStorage();
  enqueue(s, "/lists/1/items/2/check");
  enqueue(s, "/lists/1/items/3/check");
  enqueue(s, "/lists/1/items/4/check");

  const sent = [];
  let online = true;
  const send = async (path) => {
    if (!online) return "retry";
    sent.push(path);
    if (sent.length === 2) online = false;
    return "done";
  };
  assert.equal(await flush(s, send), 1);
  assert.deepEqual(sent, ["/lists/1/items/2/check", "/lists/1/items/3/check"]);

  online = true;
  assert.equal(await flush(s, send), 0);
  assert.deepEqual(sent.at(-1), "/lists/1/items/4/check");
});

test("corrupt storage counts as an empty queue", () => {
  const s = memoryStorage();
  s.setItem(KEY, "{not json");
  assert.equal(pending(s), 0);
});
