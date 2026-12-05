// Tests for static/offline.js. Run with: node --test "internal/web/jstest/*.test.mjs"
import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { enqueue, pending, flush, opposite, KEY } = require("../static/offline.js");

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

test("queues task completions and cancels them against undoing", () => {
  const s = memoryStorage();
  assert.equal(enqueue(s, "/todos/1/tasks/2/done/0"), 1);
  assert.equal(enqueue(s, "/todos/1/tasks/3/done/4"), 2);
  assert.equal(enqueue(s, "/todos/1/tasks/3/undone/4"), 1);
  // Another occurrence of the same task is a different request.
  assert.equal(enqueue(s, "/todos/1/tasks/2/undone/1"), 2);
  assert.equal(enqueue(s, "/lists/1/items/2/check"), 3); // shopping items alongside
});

test("opposite undoes a request", () => {
  assert.equal(opposite("/lists/1/items/2/check"), "/lists/1/items/2/uncheck");
  assert.equal(opposite("/lists/1/items/2/uncheck"), "/lists/1/items/2/check");
  assert.equal(opposite("/todos/1/tasks/2/done/5"), "/todos/1/tasks/2/undone/5");
  assert.equal(opposite("/todos/1/tasks/2/undone/5"), "/todos/1/tasks/2/done/5");
});

test("only accepts same-origin check-off paths", () => {
  const s = memoryStorage();
  for (const bad of [
    "https://evil.example.com/lists/1/items/2/check",
    "/lists/1/delete",
    "/lists/1/items/2/check?x=1",
    "/todos/1/tasks/2/delete",
    "/todos/1/tasks/2/done",
    "/todos/1/tasks/2/done/1/x",
  ]) {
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
