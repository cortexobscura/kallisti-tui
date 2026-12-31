const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");
const path = require("node:path");
const base = "https://example.invalid/kallisti-tui/";

async function test(browser, width, missing = false) {
  const page = await browser.newPage({ viewport: { width, height: 900 } });
  page.setDefaultTimeout(7000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (m) => {
    if (m.type() === "error") console.error(m.text());
  });
  await page.route("**/*", (route) => {
    const url = route.request().url();
    if (!url.startsWith(base)) {
      errors.push(url);
      return route.abort();
    }
    const file = url.slice(base.length) || "index.html";
    if (missing && file === "demo.wasm") return route.fulfill({ status: 404 });
    return route.fulfill({ path: path.join("dist/site", path.basename(file)) });
  });
  await page.goto(base);
  if (missing) {
    await page.getByText("Demo unavailable.", { exact: false }).waitFor();
    assert(await page.isVisible("#fallback"));
  } else {
    await page.waitForSelector('#demo[data-ready="true"]');
    const check = async (text) =>
      page.waitForFunction(
        (s) => document.querySelector(".xterm-rows").textContent.includes(s),
        text,
      );
    const scene = async (name) =>
      page.click('.modes [data-scene="' + name + '"]');
    await check("To #general");
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    if (process.env.SHOTS)
      await page.screenshot({
        path: process.env.SHOTS + "/site" + width + ".png",
      });
    await page.click("#term");
    await page.keyboard.type("count me in");
    await page.click('[data-key="esc"]');
    await page.keyboard.press("r");
    await check("count me in");
    await page.keyboard.press("Enter");
    await check("Got it");
    await page.keyboard.type("hi @mi");
    await check("› @mina");
    await page.keyboard.press("Enter");
    await page.keyboard.type("there");
    await check("hi @mina there");
    await scene("search");
    await page.keyboard.type("music");
    await page.keyboard.press("Enter");
    await check("To #music");
    await scene("voice");
    await page.keyboard.press("Enter");
    await page.keyboard.press("y");
    await check("Joined muted");
    await scene("media");
    await check("▀");
    await scene("explore");
    await check("Inbox");
    await page.click("#reset");
    await check("To #general");
  }
  assert.deepEqual(errors, []);
  await page.close();
  console.log("passed", width, missing ? "fallback" : "interactive");
}

(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
  });
  try {
    await test(browser, 1440);
    await test(browser, 375);
    await test(browser, 375, true);
  } finally {
    await browser.close();
  }
})();
