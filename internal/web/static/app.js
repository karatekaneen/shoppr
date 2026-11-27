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
  // names of previously added items, which the page embeds as JSON.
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
          this.names = JSON.parse(document.getElementById("known-items").textContent) || [];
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

  document.addEventListener("visibilitychange", updateWakeLock);
  document.addEventListener("DOMContentLoaded", updateWakeLock);
  document.addEventListener("htmx:afterSettle", updateWakeLock);
})();
