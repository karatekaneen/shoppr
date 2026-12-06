// Takes the README screenshots of a running Shoppr server filled by ./seed.
// Usage: node capture.cjs <base URL> <output directory>
// Requires Playwright with Chromium (npm install -g playwright && npx playwright install chromium).
"use strict";

const path = require("node:path");
const { chromium } = require("playwright");

const [base, outDir] = process.argv.slice(2);
if (!base || !outDir) {
  console.error("usage: node capture.cjs <base URL> <output directory>");
  process.exit(2);
}

// Session tokens created by seed/main.go.
const ANNA = "demo-anna";
const ERIK = "demo-erik";

(async () => {
  // The full browser, since the headless shell denies notifications, and a
  // Swedish locale, which date and time fields follow.
  const browser = await chromium.launch({
    channel: "chromium",
    env: { ...process.env, LANG: "sv_SE.UTF-8", LC_ALL: "sv_SE.UTF-8", LANGUAGE: "sv" },
  });
  const problems = [];

  async function phone(token, options = {}) {
    const context = await browser.newContext({
      viewport: { width: 390, height: 844 },
      deviceScaleFactor: 2,
      // A touch screen, like the phones the app is made for.
      isMobile: true,
      hasTouch: true,
      locale: "sv-SE",
      timezoneId: "Europe/Stockholm",
      // Animations off, so that every picture shows a settled page.
      reducedMotion: "reduce",
      ...options,
    });
    await context.addCookies([{ name: "shoppr_session", value: token, url: base }]);
    const page = await context.newPage();
    page.on("pageerror", (err) => problems.push(err.message));
    page.on("console", (msg) => {
      // Failed requests are expected while a phone is deliberately offline.
      if (msg.type() === "error" && !/ERR_INTERNET_DISCONNECTED|Failed to load resource|htmx:(sendError|afterRequest)/.test(msg.text())) {
        problems.push(msg.text());
      }
    });
    return page;
  }

  async function shot(page, name) {
    await page.evaluate(() => document.fonts.ready);
    await page.mouse.move(0, 0); // no hover effects
    await page.screenshot({ path: path.join(outDir, name + ".png") });
    console.log("captured", name);
  }

  const anna = await phone(ANNA);
  await anna.goto(base + "/");
  await anna.waitForSelector("text=Sommarstugan");
  await shot(anna, "01-home");

  // The account menu, opened but not used: Anna stays in Hemmet.
  await anna.click(".account-button");
  await anna.waitForSelector(".account .menu", { state: "visible" });
  await shot(anna, "20-account-menu");
  await anna.click("main h1");
  await anna.waitForSelector(".account .menu", { state: "hidden" });

  await anna.click("text=ICA Kvantum");
  await anna.waitForSelector("text=Starta handling");
  await shot(anna, "02-list");

  await anna.type(".add-item input[name=name]", "kfil");
  await anna.waitForSelector("#item-suggestions li");
  await shot(anna, "03-fuzzy-search");
  await anna.fill(".add-item input[name=name]", "");
  await anna.keyboard.press("Escape");

  // "Handla på", opened but not used, so no task is added.
  await anna.click(".trip-actions .item-menu > button");
  await anna.waitForSelector(".trip-actions .menu", { state: "visible" });
  await shot(anna, "21-shopping-task");
  await anna.click("main h1");
  await anna.waitForSelector(".trip-actions .menu", { state: "hidden" });

  // The item menu, opened but not used, so the demo data stays as it is.
  await anna.click('.item:has-text("Diskmedel") .menu-button');
  await anna.waitForSelector('.item:has-text("Diskmedel") .menu', { state: "visible" });
  await anna.evaluate(() => {
    const menu = document.querySelector('.item-menu [role="menu"]:not([style*="display: none"])');
    window.scrollTo(0, menu.getBoundingClientRect().bottom + window.scrollY - window.innerHeight + 40);
  });
  await shot(anna, "04-move-item");
  await anna.keyboard.press("Escape");

  // A swipe to the right, held just past the point where it checks the item
  // off. The gesture is staged with the classes static/app.js sets, so that
  // nothing is actually checked.
  await anna.evaluate(() => {
    document.activeElement.blur();
    const item = [...document.querySelectorAll("li.item")].find((li) => li.textContent.includes("Bananer"));
    item.classList.add("swiping", "swipe-right", "armed");
    item.style.setProperty("--swipe", "104px");
    window.scrollTo(0, item.getBoundingClientRect().top + window.scrollY - 360);
  });
  await shot(anna, "14-swipe");
  await anna.evaluate(() => {
    const item = document.querySelector("li.item.swiping");
    item.classList.remove("swiping", "swipe-right", "armed");
    item.style.removeProperty("--swipe");
  });

  const erik = await phone(ERIK);
  await erik.goto(base + "/lists/1");
  await erik.click("text=Starta handling");
  await erik.waitForSelector(".badge.live");
  for (const name of ["Mjölk", "Pasta", "Bananer"]) {
    await erik.click(`.item:has-text("${name}") button.check`);
    await erik.waitForSelector(`.item.checked:has-text("${name}")`);
  }
  await erik.waitForSelector('.toast:has-text("Bananer")');
  await shot(erik, "05-shopping");

  // Check-offs without coverage are kept and sent later.
  await erik.context().setOffline(true);
  await erik.click('.item:has-text("Krossade tomater") button.check');
  await erik.waitForSelector('.item.pending:has-text("Krossade tomater")');
  await erik.waitForSelector("#connection:not([hidden])");
  await erik.evaluate(() => window.scrollTo(0, 0));
  await shot(erik, "06-offline");
  await erik.context().setOffline(false);
  await erik.evaluate(() => window.dispatchEvent(new Event("online")));
  await erik.waitForSelector("#connection", { state: "hidden" });

  await erik.click('button:has-text("Avsluta")');
  await erik.waitForSelector("#trip-cost", { state: "visible" });
  await erik.fill("#trip-cost", "642,50");
  await shot(erik, "07-finish-with-cost");

  await erik.goto(base + "/lists/1/history");
  await erik.waitForSelector(".rows a.row");
  await shot(erik, "08-history");

  await erik.click(".rows a.row >> nth=0");
  await erik.waitForSelector("text=Kostnad");
  await shot(erik, "09-trip");

  await erik.goto(base + "/lists/1/stats");
  await erik.waitForSelector("text=Mest köpta");
  await shot(erik, "10-statistics");
  await erik.evaluate(() => {
    const heading = [...document.querySelectorAll("h3")].find((h) => h.textContent.includes("När ni handlar"));
    window.scrollTo(0, heading.getBoundingClientRect().top + window.scrollY - 90);
  });
  await shot(erik, "11-statistics-charts");

  await anna.goto(base + "/households/1");
  await anna.waitForSelector("main >> text=Medlemmar");
  await shot(anna, "12-household");

  // To-do lists: sorted by date, a repeating task, and sorted by hand. Only
  // looked at, so the demo tasks stay as they are.
  await anna.goto(base + "/todos/1");
  await anna.waitForSelector("text=Försenat");
  await shot(anna, "15-todo");

  // Pressing and holding a task opens its quick choices; only looked at.
  await anna.click('.task:has-text("Boka däckbyte") .menu-button');
  await anna.waitForSelector('.task:has-text("Boka däckbyte") .task-menu', { state: "visible" });
  await anna.evaluate(() => {
    const menu = document.querySelector(".task-menu:not([style*='display: none'])");
    window.scrollTo(0, menu.getBoundingClientRect().bottom + window.scrollY - window.innerHeight + 24);
  });
  await shot(anna, "23-task-quick-choices");
  await anna.keyboard.press("Escape");
  await anna.goto(base + "/todos/1");

  // Pressing and holding the add button opens the full form with the title.
  await anna.fill(".add-task input[name=title]", "Boka tvättstugan");
  const add = await anna.$(".add-task-button");
  const box = await add.boundingBox();
  await anna.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await anna.mouse.down();
  await anna.waitForURL(/\/todos\/1\/tasks\/new/);
  await anna.mouse.up();
  await anna.waitForSelector("text=Upprepa");
  await shot(anna, "24-new-task");
  await anna.goto(base + "/todos/1");

  await anna.click('.task:has-text("Städa badrummet") a.task-main');
  await anna.waitForSelector("text=Upprepa");
  await shot(anna, "16-task");

  await erik.goto(base + "/todos/2");
  await erik.click('button:has-text("Egen ordning")');
  await erik.waitForSelector(".drag-handle");
  await shot(erik, "17-todo-manual");

  await anna.goto(base + "/todos/3");
  await anna.waitForSelector("text=Avbocka alla");
  await shot(anna, "18-checklist");

  await anna.goto(base + "/todos/3/settings");
  await anna.waitForSelector("text=Gör till vanlig lista");
  await shot(anna, "19-todo-settings");

  await anna.goto(base + "/households");
  await anna.waitForSelector("text=Dina hushåll");
  await shot(anna, "22-households");

  // Quick search across the household, matched on the server.
  await anna.goto(base + "/households/1/search");
  await anna.fill(".search-form input[name=q]", "pa");
  await anna.waitForSelector("#search-results mark");
  await shot(anna, "25-search");

  await anna.goto(base + "/households/1/week");
  await anna.waitForSelector("text=Veckan");
  await shot(anna, "26-week");

  // The device section settles once the service worker has answered.
  // Notifications are allowed but not yet turned on for this browser.
  await anna.context().grantPermissions(["notifications"], { origin: base });
  await anna.goto(base + "/notifications");
  await anna.waitForSelector(".push-device .push-state:not([style*='display: none']):not(:has-text('Kontrollerar'))");
  await shot(anna, "27-notifications");

  const dark = await phone(ANNA, { colorScheme: "dark" });
  await dark.goto(base + "/lists/1");
  await dark.waitForSelector(".badge.live");
  await shot(dark, "13-dark-mode");

  await browser.close();
  if (problems.length > 0) {
    console.error("browser errors:\n" + problems.join("\n"));
    process.exit(1);
  }
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
