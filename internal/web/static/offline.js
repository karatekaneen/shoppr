// A queue of check-offs made while offline, kept in localStorage and sent in
// order when the connection is back. Works in the browser
// (window.ShopprOffline) and in Node for tests.
(function (root) {
  "use strict";

  const KEY = "shoppr.offline-queue";

  function load(storage) {
    try {
      const queue = JSON.parse(storage.getItem(KEY) || "[]");
      return Array.isArray(queue) ? queue : [];
    } catch {
      return [];
    }
  }

  function save(storage, queue) {
    try {
      if (queue.length === 0) {
        storage.removeItem(KEY);
      } else {
        storage.setItem(KEY, JSON.stringify(queue));
      }
    } catch {
      // Storage can be unavailable (private mode); the queue then lives only
      // as long as the page.
    }
  }

  // Only same-origin item check-offs may be queued.
  const ALLOWED = /^\/lists\/\d+\/items\/\d+\/(check|uncheck)$/;

  // enqueue adds a request path to the queue and returns the queue length.
  // A path that undoes the previous queued request for the same item cancels
  // it instead, so checking and unchecking offline sends nothing.
  function enqueue(storage, path) {
    if (!ALLOWED.test(path)) {
      throw new Error("not a check-off: " + path);
    }
    const queue = load(storage);
    const item = path.replace(/\/(check|uncheck)$/, "");
    const last = queue.length > 0 ? queue[queue.length - 1] : null;
    if (last !== null && last.replace(/\/(check|uncheck)$/, "") === item && last !== path) {
      queue.pop();
    } else {
      queue.push(path);
    }
    save(storage, queue);
    return queue.length;
  }

  function pending(storage) {
    return load(storage).length;
  }

  // flush sends queued requests in order with send(path), which resolves to
  // "done" (sent, or rejected for good, e.g. the item was deleted) or "retry"
  // (no connection or a server error). It stops at the first retry and
  // returns how many requests are still waiting.
  async function flush(storage, send) {
    let queue = load(storage);
    while (queue.length > 0) {
      const result = await send(queue[0]);
      if (result !== "done") {
        break;
      }
      queue = load(storage);
      queue.shift();
      save(storage, queue);
    }
    return queue.length;
  }

  const api = { enqueue, pending, flush, KEY };
  root.ShopprOffline = api;
  if (typeof module !== "undefined" && module.exports) module.exports = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
