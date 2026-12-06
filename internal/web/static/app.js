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
  // pushToggle turns Web Push on and off for this browser on the
  // notifications page. The server's VAPID key comes in data-key.
  function base64URL(bytes) {
    return btoa(String.fromCharCode(...new Uint8Array(bytes))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function fromBase64URL(s) {
    const raw = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
    return Uint8Array.from(raw, (c) => c.charCodeAt(0));
  }

  async function postForm(url, fields) {
    const response = await fetch(url, { method: "POST", body: new URLSearchParams(fields), credentials: "same-origin" });
    if (!response.ok) throw new Error(url + ": " + response.status);
  }

  document.addEventListener("alpine:init", () => {
    window.Alpine.data("pushToggle", () => ({
      state: "loading",
      busy: false,
      failed: false,

      async init() {
        // $el is the element an event came from in the methods below.
        this.key = this.$el.dataset.key;
        if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) {
          this.state = "unsupported";
          return;
        }
        if (Notification.permission === "denied") {
          this.state = "denied";
          return;
        }
        const registration = await navigator.serviceWorker.ready;
        const subscription = await registration.pushManager.getSubscription();
        if (subscription) {
          // Tell the server again in case it forgot the subscription.
          await this.save(subscription).catch(() => {});
        }
        this.state = subscription ? "on" : "off";
      },

      save(subscription) {
        return postForm("/notifications/subscribe", {
          endpoint: subscription.endpoint,
          p256dh: base64URL(subscription.getKey("p256dh")),
          auth: base64URL(subscription.getKey("auth")),
        });
      },

      async subscribe() {
        this.busy = true;
        this.failed = false;
        try {
          if (await Notification.requestPermission() !== "granted") {
            this.state = Notification.permission === "denied" ? "denied" : "off";
            return;
          }
          const registration = await navigator.serviceWorker.ready;
          const subscription = await registration.pushManager.subscribe({
            userVisibleOnly: true,
            applicationServerKey: fromBase64URL(this.key),
          });
          await this.save(subscription);
          this.state = "on";
        } catch (err) {
          console.warn("push subscribe", err);
          this.failed = true;
        } finally {
          this.busy = false;
        }
      },

      async unsubscribe() {
        this.busy = true;
        this.failed = false;
        try {
          const registration = await navigator.serviceWorker.ready;
          const subscription = await registration.pushManager.getSubscription();
          if (subscription) {
            await postForm("/notifications/unsubscribe", { endpoint: subscription.endpoint });
            await subscription.unsubscribe();
          }
          this.state = "off";
        } catch (err) {
          console.warn("push unsubscribe", err);
          this.failed = true;
        } finally {
          this.busy = false;
        }
      },
    }));
  });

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

  // Live updates. The refreshed part of a page (the items of a shopping list
  // or the tasks of a to-do list) names its event stream in data-events;
  // each "change" event makes it refresh itself through htmx. It also polls
  // every 30 seconds in case the stream is down.
  let source = null;
  let sourceURL = null;

  function liveList() {
    return document.querySelector("[data-events]");
  }

  // refreshItems refreshes the live list once, shortly after the last of a
  // burst of calls, so that several quick changes cause a single request.
  let refreshTimer = null;
  function refreshItems() {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      const list = liveList();
      if (list && window.htmx) window.htmx.trigger(list, "refresh");
    }, 150);
  }

  function connectEvents() {
    const list = liveList();
    const url = list ? list.dataset.events : null;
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
    if (elt && elt.hasAttribute && elt.hasAttribute("data-events") && (dragging || document.querySelector('[data-menu-open="true"]'))) {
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

  // undoes reports whether a queued request takes a check-off back.
  function undoes(path) {
    return /\/(uncheck|undone\/\d+)$/.test(path);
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
    // The tap already toggled the item optimistically; make sure it shows
    // what the queued request will do.
    const checked = !undoes(path);
    item.classList.toggle("checked", checked);
    item.classList.remove("optimistic");
    item.classList.add("pending");
    button.setAttribute("aria-pressed", String(checked));
    // The next tap should do the opposite; htmx re-reads changed attributes.
    button.setAttribute("hx-post", queue.opposite(path));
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

  // ---- Motion -------------------------------------------------------------

  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");

  // View transitions let the browser animate between the old and the new
  // page when htmx swaps content: items glide between "Att handla" and
  // "I korgen", and pages fade softly into each other. Elements that should
  // move carry a view-transition-name (see transitionName in views.go).
  function configureTransitions() {
    if (window.htmx) window.htmx.config.globalViewTransitions = !reducedMotion.matches;
  }
  document.addEventListener("DOMContentLoaded", configureTransitions);
  reducedMotion.addEventListener("change", configureTransitions);

  // Page navigations and partial updates animate differently (app.css).
  document.addEventListener("htmx:beforeTransition", (event) => {
    const target = event.detail.target;
    document.documentElement.classList.toggle("vt-page", target === document.body);
  });

  function haptic(ms) {
    if (!reducedMotion.matches && navigator.vibrate) {
      try { navigator.vibrate(ms); } catch { /* not allowed */ }
    }
  }

  // Optimistic check-off: the item changes at once, before the server
  // answers. A failed request puts it back.
  document.addEventListener("htmx:beforeRequest", (event) => {
    const button = event.detail.elt;
    if (event.defaultPrevented || !button || !button.matches || !button.matches("button.check")) return;
    const item = button.closest(".item");
    const checked = !item.classList.contains("checked");
    item.classList.toggle("checked", checked);
    item.classList.add("optimistic");
    button.setAttribute("aria-pressed", String(checked));
    haptic(8);
  });
  document.addEventListener("htmx:responseError", (event) => {
    const button = event.detail.elt;
    if (!button || !button.matches || !button.matches("button.check")) return;
    const item = button.closest(".item");
    if (!item || !item.classList.contains("optimistic")) return;
    const checked = item.classList.toggle("checked");
    item.classList.remove("optimistic");
    button.setAttribute("aria-pressed", String(checked));
  });

  // A thin bar at the top of the page while a request takes a moment. Quick
  // requests never show it, and the background refreshes of the list don't.
  let loading = 0;
  let loadingTimer = null;
  let doneTimer = null;
  const root = document.documentElement;

  function isBackground(elt) {
    return elt && elt.hasAttribute && elt.hasAttribute("data-events");
  }

  function requestEnded() {
    loading = Math.max(0, loading - 1);
    if (loading > 0) return;
    clearTimeout(loadingTimer);
    if (root.classList.contains("is-loading")) {
      root.classList.remove("is-loading");
      root.classList.add("loading-done");
      doneTimer = setTimeout(() => root.classList.remove("loading-done"), 500);
    }
  }

  // Count on the request itself: the element that sent it may be swapped
  // out before htmx's own after-request event, which then never bubbles.
  document.addEventListener("htmx:beforeSend", (event) => {
    const xhr = event.detail.xhr;
    if (isBackground(event.detail.elt) || !xhr) return;
    loading++;
    xhr.addEventListener("loadend", requestEnded, { once: true });
    if (loading === 1) {
      clearTimeout(doneTimer);
      root.classList.remove("loading-done");
      loadingTimer = setTimeout(() => root.classList.add("is-loading"), 150);
    }
  });

  // ---- Keyboard ----------------------------------------------------------

  // "/" jumps to the add field, like search in many apps. Pages without one
  // open the search instead, as Ctrl K (Cmd K) does everywhere.
  document.addEventListener("keydown", (event) => {
    const searchLink = document.querySelector(".search-link");
    if ((event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === "k") {
      if (!searchLink) return;
      event.preventDefault();
      searchLink.click();
      return;
    }
    if (event.key !== "/" || event.ctrlKey || event.metaKey || event.altKey) return;
    const t = event.target;
    if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
    const input = document.querySelector(".add-item .picker input");
    if (!input && !searchLink) return;
    event.preventDefault();
    if (!input) {
      searchLink.click();
      return;
    }
    input.focus();
    input.select();
  });

  // ---- Touch -------------------------------------------------------------

  // Swipe an item right to check it off (or back), left to delete it, and
  // press and hold to open its menu. Only touch and pen start gestures; a
  // mouse keeps the plain click and the menu button.
  const SWIPE_COMMIT = 72; // px
  const LONG_PRESS = 450; // ms
  let gesture = null;
  let suppressClick = false;

  function resetSwipe(item, animate) {
    item.classList.remove("swiping", "armed", "swipe-right", "swipe-left");
    if (animate) item.classList.add("settling");
    item.style.removeProperty("--swipe");
    if (animate) setTimeout(() => item.classList.remove("settling"), 260);
  }

  document.addEventListener("pointerdown", (event) => {
    if (event.pointerType === "mouse" || !event.isPrimary) return;
    const item = event.target.closest && event.target.closest("li.item");
    if (!item || event.target.closest(".menu, .drag-handle")) return;
    gesture = {
      item,
      id: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      dx: 0,
      mode: "pending", // pending, swipe, scroll, pressed
      armed: false,
      canDelete: !item.classList.contains("checked") && item.querySelector(".menu button.danger") !== null,
      timer: setTimeout(() => {
        if (!gesture || gesture.mode !== "pending") return;
        const menuButton = item.querySelector(".menu-button");
        if (!menuButton) return;
        gesture.mode = "pressed";
        suppressClick = true;
        haptic(12);
        menuButton.click();
      }, LONG_PRESS),
    };
    item.classList.add("pressing");
  }, { passive: true });

  document.addEventListener("pointermove", (event) => {
    if (!gesture || event.pointerId !== gesture.id) return;
    const dx = event.clientX - gesture.x;
    const dy = event.clientY - gesture.y;
    const { item } = gesture;
    if (gesture.mode === "pending") {
      if (Math.abs(dy) > 8 && Math.abs(dy) > Math.abs(dx)) {
        gesture.mode = "scroll";
        clearTimeout(gesture.timer);
        item.classList.remove("pressing");
        return;
      }
      if (Math.abs(dx) > 8) {
        gesture.mode = "swipe";
        clearTimeout(gesture.timer);
        item.classList.remove("pressing");
        item.classList.add("swiping");
        try { item.setPointerCapture(event.pointerId); } catch { /* ignore */ }
      }
    }
    if (gesture.mode !== "swipe") return;
    // Left only deletes unchecked items; resist the other way.
    let offset = dx < 0 && !gesture.canDelete ? dx / 6 : dx;
    // Rubber band past the commit point.
    const limit = SWIPE_COMMIT * 1.6;
    if (Math.abs(offset) > limit) offset = Math.sign(offset) * (limit + (Math.abs(offset) - limit) / 4);
    gesture.dx = offset;
    item.style.setProperty("--swipe", offset.toFixed(1) + "px");
    item.classList.toggle("swipe-right", offset > 0);
    item.classList.toggle("swipe-left", offset < 0);
    const armed = Math.abs(offset) >= SWIPE_COMMIT && (offset > 0 || gesture.canDelete);
    if (armed !== gesture.armed) {
      gesture.armed = armed;
      item.classList.toggle("armed", armed);
      if (armed) haptic(10);
    }
  }, { passive: true });

  function endGesture(event, cancelled) {
    if (!gesture || event.pointerId !== gesture.id) return;
    const { item, mode, armed, dx } = gesture;
    clearTimeout(gesture.timer);
    item.classList.remove("pressing");
    gesture = null;
    if (mode === "pressed") setTimeout(() => { suppressClick = false; }, 400);
    if (mode !== "swipe") return;
    suppressClick = true;
    setTimeout(() => { suppressClick = false; }, 400);
    if (cancelled || !armed) {
      resetSwipe(item, true);
      return;
    }
    if (dx > 0) {
      resetSwipe(item, true);
      item.querySelector("button.check").click();
    } else {
      item.classList.add("leaving");
      item.style.setProperty("--swipe", -item.offsetWidth + "px");
      const del = item.querySelector(".menu button.danger");
      setTimeout(() => del.click(), 160);
    }
  }
  document.addEventListener("pointerup", (event) => endGesture(event, false));
  document.addEventListener("pointercancel", (event) => endGesture(event, true));

  // Swallow the click that ends a swipe or a long press, so the item is not
  // also toggled. Clicks sent from code (event.isTrusted is false) pass.
  document.addEventListener("click", (event) => {
    if (!suppressClick || !event.isTrusted) return;
    if (!event.target.closest || !event.target.closest("li.item")) return;
    suppressClick = false;
    event.preventDefault();
    event.stopImmediatePropagation();
  }, true);

  // A long press must not also open the browser's own context menu.
  document.addEventListener("contextmenu", (event) => {
    if (event.target.closest && event.target.closest("li.item .check, li.item .task-main")) event.preventDefault();
  });

  // Press and hold the add button of a to-do list, or right-click it, to
  // open the full form for a new task with the title written so far.
  let advanced = null;
  let advancedFired = false;

  function openAdvanced(button) {
    advancedFired = true;
    haptic(12);
    const input = button.form && button.form.elements.title;
    const title = input ? input.value.trim() : "";
    window.location.assign(button.dataset.advanced + (title ? "?title=" + encodeURIComponent(title) : ""));
  }

  document.addEventListener("pointerdown", (event) => {
    const button = event.target.closest && event.target.closest("[data-advanced]");
    if (!button || !event.isPrimary || event.button > 0) return;
    advancedFired = false;
    clearTimeout(advanced && advanced.timer);
    advanced = {
      id: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      timer: setTimeout(() => openAdvanced(button), LONG_PRESS),
    };
  }, { passive: true });
  document.addEventListener("pointermove", (event) => {
    if (!advanced || event.pointerId !== advanced.id) return;
    if (Math.hypot(event.clientX - advanced.x, event.clientY - advanced.y) > 10) {
      clearTimeout(advanced.timer);
      advanced = null;
    }
  }, { passive: true });
  for (const type of ["pointerup", "pointercancel"]) {
    document.addEventListener(type, () => {
      if (advanced) clearTimeout(advanced.timer);
      advanced = null;
    });
  }
  // The click that ends the press must not also add the task.
  document.addEventListener("click", (event) => {
    if (advancedFired && event.target.closest && event.target.closest("[data-advanced]")) {
      event.preventDefault();
      event.stopImmediatePropagation();
    }
  }, true);
  document.addEventListener("contextmenu", (event) => {
    const button = event.target.closest && event.target.closest("[data-advanced]");
    if (!button) return;
    event.preventDefault();
    if (!advancedFired) openAdvanced(button);
  });

  // A failed delete puts the swiped row back.
  document.addEventListener("htmx:afterRequest", (event) => {
    if (event.detail.successful) return;
    const elt = event.detail.elt;
    const item = elt && elt.closest && elt.closest("li.item.leaving");
    if (item) {
      item.classList.remove("leaving");
      resetSwipe(item, true);
    }
  });

  // ---- Manual order ------------------------------------------------------

  // In a to-do list sorted by hand, a task is dragged by its handle. The row
  // follows the finger (or mouse) and the others make room; on release the
  // new place is posted as "after this task". The menu's "Flytta upp" and
  // "Flytta ner" do the same without dragging.
  let dragging = null;

  function placeDragged(clientY) {
    const { item, list, grab } = dragging;
    item.style.transform = "";
    const others = [...list.children].filter((li) => li !== item && li.matches("li.item"));
    const before = others.find((li) => {
      const r = li.getBoundingClientRect();
      return clientY < r.top + r.height / 2;
    });
    if (before) {
      if (item.nextElementSibling !== before) list.insertBefore(item, before);
    } else if (list.lastElementChild !== item) {
      list.appendChild(item);
    }
    const top = item.getBoundingClientRect().top;
    item.style.transform = `translateY(${(clientY - grab - top).toFixed(1)}px)`;
  }

  document.addEventListener("pointerdown", (event) => {
    const handle = event.target.closest && event.target.closest(".drag-handle");
    if (!handle || !event.isPrimary) return;
    const item = handle.closest("li.item");
    const list = item && item.parentElement;
    if (!item || !list || !item.dataset.reorder) return;
    event.preventDefault();
    dragging = {
      item,
      list,
      id: event.pointerId,
      grab: event.clientY - item.getBoundingClientRect().top,
      before: item.previousElementSibling,
    };
    item.classList.add("dragging");
    try { handle.setPointerCapture(event.pointerId); } catch { /* ignore */ }
    haptic(10);
  });

  document.addEventListener("pointermove", (event) => {
    if (!dragging || event.pointerId !== dragging.id) return;
    placeDragged(event.clientY);
  });

  function endDrag(event, cancelled) {
    if (!dragging || event.pointerId !== dragging.id) return;
    const { item, list, before } = dragging;
    dragging = null;
    item.style.transform = "";
    item.classList.remove("dragging");
    if (cancelled) {
      list.insertBefore(item, before ? before.nextElementSibling : list.firstElementChild);
      return;
    }
    const prev = item.previousElementSibling;
    if (prev === before) return;
    const after = prev && prev.dataset.taskId ? prev.dataset.taskId : "0";
    if (window.htmx) {
      window.htmx.ajax("POST", item.dataset.reorder, { target: "#tasks", swap: "outerHTML", values: { after } });
    }
  }
  document.addEventListener("pointerup", (event) => endDrag(event, false));
  document.addEventListener("pointercancel", (event) => endDrag(event, true));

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
