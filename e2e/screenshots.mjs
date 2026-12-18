// Takes the screenshots used in the README and docs from the no-Docker demo.
// Usage: node screenshots.mjs [outDir]    (needs ../bin/slynk-demo: run `make demo-build`)

import { spawn } from "node:child_process";
import { mkdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "@playwright/test";

const here = dirname(fileURLToPath(import.meta.url));
const out = resolve(process.argv[2] || join(here, "../docs/screenshots"));
mkdirSync(out, { recursive: true });
const PASS = "slynk-demo-pass";

function demo(port, ...args) {
  const p = spawn(join(here, "../bin/slynk-demo"), ["-listen", `127.0.0.1:${port}`, "-fast", ...args], { stdio: "ignore" });
  return p;
}
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
async function ready(port) {
  for (let i = 0; i < 50; i++) {
    try {
      if ((await fetch(`http://127.0.0.1:${port}/healthz`)).ok) return;
    } catch {}
    await wait(100);
  }
  throw new Error("demo did not start");
}

const browser = await chromium.launch();
async function session(port, { width, height, scheme, mobile }) {
  const ctx = await browser.newContext({ viewport: { width, height }, colorScheme: scheme, deviceScaleFactor: 2, isMobile: !!mobile, hasTouch: !!mobile });
  const page = await ctx.newPage();
  await page.goto(`http://127.0.0.1:${port}/`);
  return { ctx, page };
}
async function login(page) {
  await page.getByLabel("Password").fill(PASS);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByRole("heading", { name: "Downloads" }).waitFor();
  await wait(1300); // let bars settle and posters load
}

const normal = demo(8471);
await ready(8471);
try {
  for (const [name, opts] of Object.entries({
    desktop: { width: 1360, height: 900, scheme: "light" },
    "desktop-dark": { width: 1360, height: 900, scheme: "dark" },
    mobile: { width: 390, height: 844, scheme: "light", mobile: true },
    "mobile-dark": { width: 390, height: 844, scheme: "dark", mobile: true },
  })) {
    const { ctx, page } = await session(8471, opts);
    if (name === "desktop") await page.screenshot({ path: join(out, "login.png") });
    await login(page);
    if (!name.startsWith("mobile")) await page.screenshot({ path: join(out, `home-${name}.png`) }); // a full-page phone shot of Home is far too long
    await page.goto(`http://127.0.0.1:8471/#/library`);
    await page.locator(".tile").first().waitFor();
    await wait(800);
    await page.screenshot({ path: join(out, `library-${name}.png`), fullPage: name.startsWith("mobile") });
    if (name === "desktop") {
      await page.locator(".tile").first().getByRole("button", { name: "Preview" }).click();
      await page.locator("dialog video").waitFor();
      await wait(1200);
      await page.screenshot({ path: join(out, "preview.png") });
      await page.keyboard.press("Escape");
      await page
        .getByRole("button", { name: /^Delete for good:/ })
        .first()
        .click();
      await wait(300);
      await page.screenshot({ path: join(out, "delete-confirm.png") });
    }
    await ctx.close();
  }
  // VPN off
  {
    const { ctx, page } = await session(8471, { width: 1360, height: 900, scheme: "light" });
    await login(page);
    await page.getByRole("switch").click();
    await page.locator(".switch[data-state=off]").waitFor();
    await wait(1500);
    await page.screenshot({ path: join(out, "vpn-off.png") });
    await ctx.close();
  }
} finally {
  normal.kill();
}

const low = demo(8472, "-disk", "critical");
await ready(8472);
try {
  const { ctx, page } = await session(8472, { width: 1360, height: 900, scheme: "light" });
  await login(page);
  await page.screenshot({ path: join(out, "low-disk.png") });
  await ctx.close();
} finally {
  low.kill();
}
await browser.close();
console.log("screenshots in", out);
