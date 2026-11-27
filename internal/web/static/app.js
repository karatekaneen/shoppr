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

  document.addEventListener("visibilitychange", updateWakeLock);
  document.addEventListener("DOMContentLoaded", updateWakeLock);
  document.addEventListener("htmx:afterSettle", updateWakeLock);
})();
