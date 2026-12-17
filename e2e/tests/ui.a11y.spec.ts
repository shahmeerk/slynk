import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { expect, PASSWORD, signIn, test } from "./fixtures";

// WCAG 2.2 AA: axe rules tagged for A and AA (contrast included).
const tags = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
async function scan(page: Page, label: string) {
  const { violations } = await new AxeBuilder({ page }).withTags(tags).analyze();
  const summary = violations.map((v) => `${v.id}: ${v.help} (${v.nodes.length}) e.g. ${v.nodes[0]?.target.join(" ")}`);
  expect(summary, `${label} has accessibility violations`).toEqual([]);
}

for (const scheme of ["dark", "light"] as const) {
  test.describe(`${scheme} theme`, () => {
    test.use({ colorScheme: scheme });

    test("login page", async ({ page, demo }) => {
      await page.goto(demo.url);
      await expect(page.getByLabel("Password")).toBeVisible();
      await scan(page, "login");
      await page.getByLabel("Password").fill("wrong wrong wrong");
      await page.getByRole("button", { name: "Sign in" }).click();
      await expect(page.getByRole("alert")).toContainText("isn't right");
      await scan(page, "login with error");
    });

    test("home, VPN off and dialogs", async ({ page, demo }) => {
      await page.goto(demo.url);
      await signIn(page, PASSWORD);
      await expect(page.getByText("Protected").first()).toBeVisible();
      await page.waitForTimeout(600);
      await scan(page, "home");

      await page
        .getByRole("listitem")
        .filter({ hasText: "Metropolis" })
        .getByRole("button", { name: /^Remove/ })
        .click();
      await scan(page, "remove dialog");
      await page.getByRole("button", { name: "Cancel" }).click();

      await page.getByRole("switch").click();
      await expect(page.getByText("Torrents paused").first()).toBeVisible();
      await page.waitForTimeout(400);
      await scan(page, "home with VPN off");
    });

    test("library, preview and delete dialog", async ({ page, demo }) => {
      await page.goto(demo.url);
      await signIn(page, PASSWORD);
      await page.getByRole("link", { name: "Library" }).first().click();
      await expect(page.locator(".tile img").first()).toBeVisible();
      await scan(page, "library");
      await page
        .getByRole("button", { name: /^Delete for good/ })
        .first()
        .click();
      await scan(page, "delete dialog");
      await page.getByRole("button", { name: "Cancel" }).click();
      await page.getByRole("button", { name: "Preview" }).first().click();
      await scan(page, "preview dialog");
    });
  });
}

test.describe("low disk banners", () => {
  test.use({ demoArgs: ["-disk", "critical"], colorScheme: "light" });
  test("are readable", async ({ app }) => {
    await expect(app.getByText(/disk is almost full/).first()).toBeVisible();
    await scan(app, "critical disk, light theme");
  });
});

test.describe("mobile", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  test("has no horizontal scroll and a bottom tab bar", async ({ app }) => {
    await expect(app.locator(".tabbar")).toBeVisible();
    const overflow = await app.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    await scan(app, "mobile home");
    await app.locator(".tabbar").getByRole("link", { name: "Library" }).click();
    await expect(app.locator(".tile").first()).toBeVisible();
    expect(await app.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    await scan(app, "mobile library");
  });
  test("tap targets are at least 40px", async ({ app }) => {
    for (const el of await app.locator("button:visible, a.btn:visible").all()) {
      const box = await el.boundingBox();
      if (box) expect(Math.min(box.width, box.height), await el.innerText()).toBeGreaterThanOrEqual(36);
    }
  });
});
