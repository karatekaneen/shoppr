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
  const browser = await chromium.launch();
  const problems = [];

  async function phone(token, options = {}) {
    const context = await browser.newContext({
      viewport: { width: 390, height: 844 },
      deviceScaleFactor: 2,
      locale: "sv-SE",
      timezoneId: "Europe/Stockholm",
      ...options,
    });
    await context.addCookies([{ name: "shoppr_session", value: token, url: base }]);
    const page = await context.newPage();
    page.on("pageerror", (err) => problems.push(err.message));
    page.on("console", (msg) => {
      if (msg.type() === "error") problems.push(msg.text());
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

  await anna.click("text=ICA Kvantum");
  await anna.waitForSelector("text=Starta handling");
  await shot(anna, "02-list");

  await anna.type(".add-item input[name=name]", "kfil");
  await anna.waitForSelector("#item-suggestions li");
  await shot(anna, "03-fuzzy-search");
  await anna.fill(".add-item input[name=name]", "");
  await anna.keyboard.press("Escape");

  const erik = await phone(ERIK);
  await erik.goto(base + "/lists/1");
  await erik.click("text=Starta handling");
  await erik.waitForSelector(".badge.live");
  for (const name of ["Mjölk", "Pasta", "Bananer"]) {
    await erik.click(`.item:has-text("${name}") button.check`);
    await erik.waitForSelector(`.item.checked:has-text("${name}")`);
  }
  await erik.waitForSelector('.toast:has-text("Bananer")');
  await shot(erik, "04-shopping");

  await erik.click('button:has-text("Avsluta")');
  await erik.waitForSelector("#trip-cost", { state: "visible" });
  await erik.fill("#trip-cost", "642,50");
  await shot(erik, "05-finish-with-cost");

  await erik.goto(base + "/lists/1/history");
  await erik.waitForSelector(".rows a.row");
  await shot(erik, "06-history");

  await erik.click(".rows a.row >> nth=0");
  await erik.waitForSelector("text=Kostnad");
  await shot(erik, "07-trip");

  await erik.goto(base + "/lists/1/stats");
  await erik.waitForSelector("text=Mest köpta");
  await shot(erik, "08-statistics");
  await erik.evaluate(() => {
    const heading = [...document.querySelectorAll("h3")].find((h) => h.textContent.includes("När ni handlar"));
    window.scrollTo(0, heading.getBoundingClientRect().top + window.scrollY - 90);
  });
  await shot(erik, "09-statistics-charts");

  await anna.goto(base + "/households/1");
  await anna.waitForSelector("text=Medlemmar");
  await shot(anna, "10-household");

  const dark = await phone(ANNA, { colorScheme: "dark" });
  await dark.goto(base + "/lists/1");
  await dark.waitForSelector(".badge.live");
  await shot(dark, "11-dark-mode");

  await browser.close();
  if (problems.length > 0) {
    console.error("browser errors:\n" + problems.join("\n"));
    process.exit(1);
  }
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
