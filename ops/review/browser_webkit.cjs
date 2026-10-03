#!/usr/bin/env node
// Run from server/ after installing Playwright in bin/codex-tmp/playwright.
const path = require("node:path");
const { webkit } = require(path.resolve("bin/codex-tmp/playwright/node_modules/playwright"));

(async () => {
  const browser = await webkit.launch();
  try {
    const base = process.argv[2];
    for (const scheme of ["light", "dark"]) {
      const context = await browser.newContext({ colorScheme: scheme });
      const fresh = await context.newPage();
      await fresh.goto(base + "/");
      const theme = await fresh.evaluate(() => ({ saved: document.documentElement.dataset.theme, actual: getComputedStyle(document.documentElement).colorScheme }));
      if (theme.saved || theme.actual !== scheme) throw Error(`system ${scheme} theme was not respected`);
      await context.close();
    }
    const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
    await page.goto(base + "/");
    await page.evaluate(() => { window.__navigationMarker = 1; window.__header = document.getElementById("site-header"); });
    await page.locator('a[href="/c/abc-001"]').first().click();
    await page.waitForURL("**/c/abc-001");
    if (!await page.evaluate(() => window.__navigationMarker === 1 && window.__header === document.getElementById("site-header"))) throw Error("page navigation reloaded document or header");
    if (!await page.evaluate(() => [...document.querySelectorAll('#leaderboard th')].every(el => el.textContent.trim() !== "Date") && !document.querySelector('#leaderboard .tag.demo') && document.querySelector('#leaderboard table tbody tr td:nth-child(3)')?.querySelectorAll('.token-value, .token-split').length === 3)) throw Error("leaderboard date, demo label, or token lines incorrect");
    await page.evaluate(() => { window.__aside = document.querySelector(".challenge-layout aside"); });
    await page.locator('turbo-frame#leaderboard a[href*="board=informed"]').first().click();
    await page.waitForURL("**/c/abc-001?board=informed&sort=tokens");
    await page.locator('turbo-frame#leaderboard a[aria-current="page"]', { hasText: "Informed" }).waitFor();
    if (!await page.evaluate(() => window.__aside === document.querySelector(".challenge-layout aside") && window.__navigationMarker === 1)) throw Error("tab switch replaced sidebar or document");
    await page.goBack();
    await page.locator('turbo-frame#leaderboard a[aria-current="page"]', { hasText: "Blind" }).waitFor();
    await page.goForward();
    try {
      await page.locator('turbo-frame#leaderboard a[aria-current="page"]', { hasText: "Informed" }).waitFor({ timeout: 10000 });
    } catch (error) {
      console.error("Forward state:", page.url(), await page.locator('turbo-frame#leaderboard').getAttribute("src"), await page.locator('turbo-frame#leaderboard a[aria-current="page"]').allTextContents());
      throw error;
    }
    await page.locator('turbo-frame#leaderboard a[href^="/r/"]').first().click();
    await page.waitForURL("**/r/*");
    if (!await page.evaluate(() => window.__navigationMarker === 1 && window.__header === document.getElementById("site-header"))) throw Error("run page reloaded document or header");
    if (!await page.evaluate(() => [...document.querySelectorAll("dt")].some(el => el.textContent.trim() === "Submitted"))) throw Error("run page lost submitted date");
    await page.goBack();
    await page.locator("turbo-frame#leaderboard").waitFor();
    await page.locator('turbo-frame#leaderboard a[href^="/u/"]').first().click();
    await page.waitForURL("**/u/*");
    if (!await page.evaluate(() => window.__navigationMarker === 1 && window.__header === document.getElementById("site-header"))) throw Error("profile page reloaded document or header");
    const before = await page.evaluate(() => getComputedStyle(document.documentElement).colorScheme);
    await page.locator("#theme-toggle").click();
    const chosen = await page.evaluate(() => document.documentElement.dataset.theme);
    if (chosen === before) throw Error("theme toggle did not change theme");
    await page.reload();
    if (await page.evaluate(() => document.documentElement.dataset.theme) !== chosen) throw Error("theme did not persist");
    if (process.argv.includes("--live")) {
      console.log("WebKit live: PASS");
      return;
    }
    await page.goto(base + "/dev/login?as=alice");
    await page.locator("#site-header .account-menu").waitFor();
    if (!await page.evaluate(() => document.getElementById("theme-toggle").getBoundingClientRect().x < document.querySelector("#site-header .account-menu").getBoundingClientRect().x)) throw Error("theme toggle is not left of profile");
    await page.evaluate(() => { window.__signedHeader = document.getElementById("site-header"); });
    await page.locator('#site-header .account-dropdown a[href^="/u/"]').evaluate(link => link.click());
    await page.waitForURL("**/u/*");
    if (!await page.evaluate(() => window.__signedHeader === document.getElementById("site-header") && !!document.querySelector('#site-header .account-dropdown a[href^="/u/"][aria-current="page"]'))) throw Error("signed profile navigation lost header");
    await page.locator('#site-header .account-dropdown a[href="/settings"]').evaluate(link => link.click());
    await page.waitForURL("**/settings");
    if (!await page.evaluate(() => window.__signedHeader === document.getElementById("site-header") && !!document.querySelector('#site-header .account-dropdown a[href="/settings"][aria-current="page"]'))) throw Error("settings navigation lost header");
    await page.screenshot({ path: "bin/codex-tmp/webkit-theme.png" });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(base + "/c/abc-001?board=informed");
    if (!await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)) throw Error("mobile horizontal overflow");
    await page.screenshot({ path: "bin/codex-tmp/webkit-mobile.png" });
    console.log("WebKit: PASS");
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
