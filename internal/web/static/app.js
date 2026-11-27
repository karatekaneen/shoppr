// Small client-side helpers. Everything else is server rendered with htmx.
(() => {
  "use strict";

  if ("serviceWorker" in navigator) {
    window.addEventListener("load", () => {
      navigator.serviceWorker.register("/sw.js").catch((err) => console.warn("service worker", err));
    });
  }

  // Keep the screen on while shopping. A page asks for it by containing an
  // element with the data-wake-lock attribute (the active trip bar).
  let wakeLock = null;

  async function updateWakeLock() {
    const wanted = document.visibilityState === "visible" && document.querySelector("[data-wake-lock]") !== null;
    if (!("wakeLock" in navigator)) return;
    try {
      if (wanted && wakeLock === null) {
        wakeLock = await navigator.wakeLock.request("screen");
        wakeLock.addEventListener("release", () => { wakeLock = null; });
      } else if (!wanted && wakeLock !== null) {
        await wakeLock.release();
        wakeLock = null;
      }
    } catch (err) {
      console.warn("wake lock", err);
    }
  }

  // itemPicker is the name field of the add item form. It fuzzy searches the
  // names of previously added items, which the form carries as JSON.
  document.addEventListener("alpine:init", () => {
    window.Alpine.data("itemPicker", () => ({
      form: null,
      names: [],
      query: "",
      open: false,
      active: -1,

      init() {
        // $refs is not reliable when methods are called from inside x-for.
        this.form = this.$el;
        try {
          this.names = JSON.parse(this.$el.dataset.knownItems || "[]") || [];
        } catch {
          this.names = [];
        }
      },

      get results() {
        if (!this.query.trim()) return [];
        const results = window.ShopprFuzzy.search(this.query, this.names, 8);
        // Nothing to suggest when the only match is what was typed.
        if (results.length === 1 && window.ShopprFuzzy.sameName(results[0].item, this.query)) return [];
        return results;
      },

      get showList() {
        return this.open && this.results.length > 0;
      },

      segments(result) {
        return window.ShopprFuzzy.segments(result.item, result.indices);
      },

      typed() {
        this.open = true;
        this.active = -1;
      },

      move(step) {
        const n = this.results.length;
        if (n === 0) return;
        this.open = true;
        // Positions run from -1 (the typed text) to n - 1 and wrap around.
        this.active = ((this.active + 1 + step + n + 1) % (n + 1)) - 1;
      },

      // enter picks the highlighted suggestion instead of submitting.
      enter(event) {
        if (this.showList && this.active >= 0) {
          event.preventDefault();
          this.choose(this.active);
        }
      },

      choose(index) {
        const result = this.results[index];
        if (!result) return;
        this.query = result.item;
        this.open = false;
        this.active = -1;
        this.$nextTick(() => this.form.elements.quantity.focus());
      },

      // added resets the form after an item was added and remembers the name.
      added() {
        const name = this.query.trim();
        if (name && !this.names.some((n) => window.ShopprFuzzy.sameName(n, name))) {
          this.names.unshift(name);
        }
        this.form.reset();
        this.query = "";
        this.open = false;
        this.active = -1;
        this.form.elements.name.focus();
      },
    }));
  });

  // Live updates. The item list names its event stream in data-events; each
  // "change" event makes it refresh itself through htmx. The list also polls
  // every 30 seconds in case the stream is down.
  let source = null;
  let sourceURL = null;

  // refreshItems refreshes the item list once, shortly after the last of a
  // burst of calls, so that several quick changes cause a single request.
  let refreshTimer = null;
  function refreshItems() {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      const items = document.getElementById("items");
      if (items && window.htmx) window.htmx.trigger(items, "refresh");
    }, 150);
  }

  function connectEvents() {
    const items = document.getElementById("items");
    const url = items ? items.dataset.events : null;
    if (url === sourceURL) return;
    if (source) source.close();
    source = null;
    sourceURL = url || null;
    if (!sourceURL || !("EventSource" in window)) return;
    let failed = false;
    source = new EventSource(sourceURL);
    source.addEventListener("change", refreshItems);
    source.addEventListener("error", () => { failed = true; });
    source.addEventListener("open", () => {
      // Catch up on whatever happened while disconnected.
      if (failed) refreshItems();
      failed = false;
      sendQueued();
    });
  }

  // While an item menu is open, hold back refreshes of the list so that the
  // menu does not close under the finger.
  document.addEventListener("htmx:beforeRequest", (event) => {
    const elt = event.detail.elt;
    if (elt && elt.id === "items" && document.querySelector('[data-menu-open="true"]')) {
      event.preventDefault();
    }
  });

  // Offline check-offs. When a check or uncheck cannot reach the server, the
  // item is toggled on the page, the request is queued (static/offline.js),
  // and the queue is sent when the connection is back.
  const queue = window.ShopprOffline;

  function storage() {
    try {
      return window.localStorage;
    } catch {
      return null;
    }
  }

  const memory = new Map();
  const fallbackStorage = {
    getItem: (k) => (memory.has(k) ? memory.get(k) : null),
    setItem: (k, v) => memory.set(k, v),
    removeItem: (k) => memory.delete(k),
  };
  const store = storage() || fallbackStorage;

  function updateConnection() {
    const banner = document.getElementById("connection");
    if (!banner) return;
    const waiting = queue ? queue.pending(store) : 0;
    const offline = !navigator.onLine;
    const text = banner.querySelector(".connection-text");
    if (offline) {
      text.textContent = waiting > 0
        ? `Offline · ${waiting} ${waiting === 1 ? "ändring väntar" : "ändringar väntar"}`
        : "Offline · avbockningar sparas tills du är online";
    } else if (waiting > 0) {
      text.textContent = `Skickar ${waiting} ${waiting === 1 ? "ändring" : "ändringar"}…`;
    }
    banner.hidden = !offline && waiting === 0;
  }

  function opposite(path) {
    return path.endsWith("/uncheck") ? path.replace(/\/uncheck$/, "/check") : path.replace(/\/check$/, "/uncheck");
  }

  document.addEventListener("htmx:sendError", (event) => {
    const button = event.detail.elt;
    if (!queue || !button || !button.matches("button.check")) return;
    const path = button.getAttribute("hx-post");
    try {
      queue.enqueue(store, path);
    } catch {
      return;
    }
    const item = button.closest(".item");
    const checked = item.classList.toggle("checked");
    item.classList.add("pending");
    button.setAttribute("aria-pressed", String(checked));
    // The next tap should do the opposite; htmx re-reads changed attributes.
    button.setAttribute("hx-post", opposite(path));
    window.htmx.process(button);
    updateConnection();
  });

  let sending = false;
  async function sendQueued() {
    if (!queue || sending || !navigator.onLine || queue.pending(store) === 0) {
      updateConnection();
      return;
    }
    sending = true;
    updateConnection();
    try {
      await queue.flush(store, async (path) => {
        try {
          const response = await fetch(path, {
            method: "POST",
            credentials: "same-origin",
            headers: { "HX-Request": "true" },
          });
          // A 4xx means the item is gone or no longer ours: drop it.
          return response.ok || (response.status >= 400 && response.status < 500) ? "done" : "retry";
        } catch {
          return "retry";
        }
      });
    } finally {
      sending = false;
    }
    updateConnection();
    refreshItems();
  }

  window.addEventListener("online", sendQueued);
  window.addEventListener("offline", updateConnection);
  setInterval(sendQueued, 15000);

  // The service worker keeps a copy of each list page for offline use; drop
  // those copies when signing out.
  if (location.pathname === "/login" && "caches" in window) {
    caches.delete("shoppr-pages").catch(() => {});
  }

  function pageReady() {
    connectEvents();
    updateConnection();
  }

  document.addEventListener("DOMContentLoaded", pageReady);
  document.addEventListener("htmx:afterSettle", pageReady);
  document.addEventListener("visibilitychange", updateWakeLock);
  document.addEventListener("DOMContentLoaded", updateWakeLock);
  document.addEventListener("htmx:afterSettle", updateWakeLock);
})();
