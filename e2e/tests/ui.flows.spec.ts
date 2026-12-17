import { Buffer } from "node:buffer";
import { expect, signIn, test } from "./fixtures";

const MAGNET = "magnet:?xt=urn:btih:c12fe1c06bba254a9dc9f519b335aa7c1367a88a&dn=Big+Buck+Bunny";

test.describe("sign in", () => {
  test("wrong password is explained, right password gets in, sign out returns", async ({ page, demo }) => {
    await page.goto(demo.url);
    await expect(page.getByRole("heading", { name: "Slynk" })).toBeVisible();
    await page.getByLabel("Password").fill("not the password");
    await page.getByRole("button", { name: "Sign in" }).click();
    await expect(page.getByRole("alert")).toContainText("isn't right");
    await signIn(page);
    await expect(page.getByText("Protected").first()).toBeVisible();
    await page.getByRole("button", { name: "Sign out" }).click();
    await expect(page.getByLabel("Password")).toBeVisible();
    await page.reload();
    await expect(page.getByLabel("Password")).toBeVisible(); // session is really gone
  });

  test("the login form locks after repeated failures", async ({ page, demo }) => {
    await page.goto(demo.url);
    for (let i = 0; i < 6; i++) {
      await page.getByLabel("Password").fill(`wrong-${i}-password`);
      await page.getByRole("button", { name: "Sign in" }).click();
      await expect(page.getByRole("button", { name: "Sign in" })).toBeEnabled();
    }
    await expect(page.getByRole("alert")).toContainText("Too many tries");
  });
});

test.describe("VPN", () => {
  test("switching off pauses torrents and blocks adding; switching on resumes", async ({ app }) => {
    const sw = app.getByRole("switch");
    await expect(sw).toBeChecked();
    await expect(app.getByRole("listitem").filter({ hasText: "ubuntu-24.04.1" }).getByText("Downloading")).toBeVisible();

    await sw.click();
    await expect(app.getByText("Torrents paused").first()).toBeVisible();
    await expect(app.locator(".shield")).toContainText("Not protected");
    await expect(sw).not.toBeChecked();
    await expect(app.getByRole("listitem").filter({ hasText: "ubuntu-24.04.1" }).getByText("Paused")).toBeVisible();
    await expect(app.getByRole("button", { name: "Add link" })).toBeDisabled();
    await expect(app.getByText("Turn the VPN on to add downloads.")).toBeVisible();
    await expect(app.getByText("Hidden: VPN not connected")).toBeVisible();

    await sw.click();
    await expect(app.locator(".shield")).toContainText("Protected");
    await expect(sw).toBeChecked();
    await expect(app.getByRole("listitem").filter({ hasText: "ubuntu-24.04.1" }).getByText("Downloading")).toBeVisible();
    await expect(app.getByRole("button", { name: "Add link" })).toBeEnabled();
  });

  test("the switch works from the keyboard", async ({ app }) => {
    const sw = app.getByRole("switch");
    await sw.focus();
    await app.keyboard.press("Space");
    await expect(app.locator(".shield")).toContainText("Not protected");
  });

  test("shows the exit details while connected", async ({ app }) => {
    await expect(app.getByText("185.213.154.68")).toBeVisible();
    await expect(app.getByText("Amsterdam, Netherlands")).toBeVisible();
  });
});

test.describe("adding downloads", () => {
  test("paste a magnet link and pick a category", async ({ app }) => {
    await app.getByLabel("Magnet link or .torrent link").fill(MAGNET);
    await app.getByRole("radio", { name: "TV" }).check({ force: true });
    await app.getByRole("button", { name: "Add link" }).click();
    await expect(app.getByText("Added.")).toBeVisible();
    const row = app.getByRole("listitem").filter({ hasText: "Big Buck Bunny" });
    await expect(row).toBeVisible();
    await expect(row.getByText("TV", { exact: true })).toBeVisible();
    await expect(app.getByLabel("Magnet link or .torrent link")).toHaveValue("");
  });

  test("upload a .torrent file", async ({ app }) => {
    await app.locator("#file").setInputFiles({
      name: "debian-12.torrent",
      mimeType: "application/x-bittorrent",
      buffer: Buffer.from("d8:announce20:http://t.example/ann4:infod6:lengthi1e4:name1:aee"),
    });
    await expect(app.getByText("debian-12.torrent")).toBeVisible();
    await expect(app.getByRole("button", { name: "Add file" })).toBeVisible();
    await app.getByRole("button", { name: "Add file" }).click();
    await expect(app.getByRole("listitem").filter({ hasText: "debian-12" })).toBeVisible();
  });

  test("bad input explains what to do next", async ({ app }) => {
    await app.getByRole("button", { name: "Add link" }).click();
    await expect(app.getByText("Paste a magnet link or choose a .torrent file first.")).toBeVisible();
    await app.getByLabel("Magnet link or .torrent link").fill("hello there");
    await app.getByRole("button", { name: "Add link" }).click();
    await expect(app.getByText("use a magnet link or an http")).toBeVisible();
    await app.getByLabel("Magnet link or .torrent link").fill("http://192.168.1.1/x.torrent");
    await app.getByRole("button", { name: "Add link" }).click();
    await expect(app.getByText("local network aren't allowed")).toBeVisible();
  });
});

test.describe("downloads", () => {
  test("pause and resume a download", async ({ app }) => {
    const row = app.getByRole("listitem").filter({ hasText: "Elephants.Dream" });
    await row.getByRole("button", { name: /^Pause/ }).click();
    await expect(row.getByText("Paused")).toBeVisible();
    await row.getByRole("button", { name: /^Resume/ }).click();
    await expect(row.getByText("Downloading")).toBeVisible();
  });

  test("progress advances live", async ({ app }) => {
    const bar = app.getByRole("progressbar", { name: /ubuntu/ });
    const before = Number(await bar.getAttribute("aria-valuenow"));
    await expect.poll(async () => Number(await bar.getAttribute("aria-valuenow")), { timeout: 20_000 }).toBeGreaterThan(before);
  });

  test("shows what is uploading, and that finished downloads stopped uploading", async ({ app }) => {
    const ubuntu = app.getByRole("listitem").filter({ hasText: "ubuntu-24.04.1" });
    await expect(ubuntu.locator(".dl-up")).toContainText(/KB\/s · \d+(\.\d)? MB sent/);
    await app.getByText(/^Finished \(/).click();
    const sintel = app.getByRole("list", { name: "Finished downloads" }).getByRole("listitem").filter({ hasText: "Sintel" });
    await expect(sintel.locator(".dl-up")).toContainText("sent, now stopped");
  });

  test("remove asks first, cancel keeps it, confirm removes it", async ({ app }) => {
    const row = app.getByRole("listitem").filter({ hasText: "Metropolis" });
    await row.getByRole("button", { name: /^Remove/ }).click();
    await expect(app.getByRole("dialog")).toContainText("Remove this download?");
    await app.getByRole("button", { name: "Cancel" }).click();
    await expect(row).toBeVisible();
    await row.getByRole("button", { name: /^Remove/ }).click();
    await app.getByRole("button", { name: "Remove", exact: true }).click();
    await expect(row).toHaveCount(0);
  });

  test("finished downloads are tucked away", async ({ app }) => {
    await expect(app.getByText(/^Finished \(5\)/)).toBeVisible();
    await expect(app.getByRole("listitem").filter({ hasText: "Big.Buck.Bunny.2008" })).toBeHidden();
  });
});

test.describe("library", () => {
  test.beforeEach(async ({ app }) => {
    await app.getByRole("link", { name: "Library" }).first().click();
    await expect(app.locator(".tile").first()).toBeVisible();
  });

  test("lists items with posters, size and flags", async ({ app }) => {
    await expect(app.locator(".tile")).toHaveCount(5);
    await expect(app.getByText("Big Buck Bunny 2008 1080p")).toBeVisible();
    await expect(app.locator(".tile img").first()).toBeVisible();
    await expect(app.getByText("1 risky file (never run)")).toBeVisible();
    await expect(app.getByText("Jellyfin is scanning")).toBeVisible();
    await expect(app.getByRole("link", { name: "Watch on TV" }).first()).toHaveAttribute("href", /jellyfin\.example:8096\/web\/index\.html#!\/details\?id=/);
  });

  test("shows picture and sound quality, with advice for the player", async ({ app }) => {
    const tears = app.locator(".tile", { hasText: "Tears of Steel" });
    await expect(tears.getByRole("list", { name: "Quality" }).getByRole("listitem")).toHaveText(["4K", "Dolby Vision", "Dolby Atmos (DD+)"]);
    await expect(tears.getByText("Dolby Atmos plays untouched on Fire TV.")).toBeVisible();
    const sintel = app.locator(".tile", { hasText: "Sintel" });
    await expect(sintel.locator('.qnote[data-level="warn"]')).toContainText("Pick the Dolby track");
    await expect(app.locator(".tile", { hasText: "Cosmos Laundromat" }).locator(".badges")).toHaveCount(0);
  });

  test("shows virus scan results and flags threats", async ({ app }) => {
    const sintel = app.locator(".tile", { hasText: "Sintel" });
    await expect(sintel.getByText("Virus found", { exact: true })).toBeVisible();
    await expect(sintel.locator('.qnote[data-level="bad"]')).toContainText("moved to quarantine: extras/codec-pack.zip (Eicar-Test-Signature)");
    await expect(app.locator(".tile", { hasText: "Big Buck Bunny" }).locator('.qnote[data-level="ok"]', { hasText: "No viruses found" })).toBeVisible();
  });

  test("preview opens a player and closes cleanly", async ({ app }) => {
    await app.locator(".tile").filter({ hasText: "Sintel" }).getByRole("button", { name: "Preview" }).click();
    const dlg = app.getByRole("dialog");
    await expect(dlg.locator("video")).toHaveAttribute("src", /\/api\/library\/.+\/stream\?file=/);
    const res = await app.request.get(new URL((await dlg.locator("video").getAttribute("src"))!, app.url()).href, { headers: { Range: "bytes=0-99" } });
    expect(res.status()).toBe(206);
    await app.keyboard.press("Escape");
    await expect(dlg).toHaveCount(0);
  });

  test("delete needs confirmation and removes the item for good", async ({ app, demo }) => {
    const tile = app.locator(".tile").filter({ hasText: "Sintel" });
    await tile.getByRole("button", { name: /^Delete for good/ }).click();
    const dlg = app.getByRole("dialog");
    await expect(dlg).toContainText("can't be undone");
    await expect(dlg.getByRole("button", { name: "Cancel" })).toBeFocused(); // never defaults to the destructive button
    await dlg.getByRole("button", { name: "Cancel" }).click();
    await expect(tile).toBeVisible();

    await tile.getByRole("button", { name: /^Delete for good/ }).click();
    await app.getByRole("dialog").getByRole("button", { name: "Delete for good" }).click();
    await expect(app.getByText("Deleted “Sintel 2010 720p”.")).toBeVisible();
    await expect(tile).toHaveCount(0);
    await expect(app.locator(".tile")).toHaveCount(4);
    // and it's really gone server-side, torrent included
    await app.reload();
    await expect(app.locator(".tile")).toHaveCount(4);
    await app.getByRole("link", { name: "Home" }).first().click();
    await expect(app.getByText(/^Finished \(4\)/)).toBeVisible();
    void demo;
  });
});

test.describe("disk guard", () => {
  test.use({ demoArgs: ["-disk", "critical"] });
  test("blocks new downloads and tells you how to fix it", async ({ app }) => {
    await expect(app.getByText(/disk is almost full/).first()).toBeVisible();
    await app.getByLabel("Magnet link or .torrent link").fill(MAGNET);
    await app.getByRole("button", { name: "Add link" }).click();
    await expect(app.getByText(/Delete something from the library first/)).toBeVisible();
  });
});

test.describe("low disk warning", () => {
  test.use({ demoArgs: ["-disk", "low"] });
  test("warns but still allows downloads", async ({ app }) => {
    await expect(app.getByText(/Running low/)).toBeVisible();
    await app.getByLabel("Magnet link or .torrent link").fill(MAGNET);
    await app.getByRole("button", { name: "Add link" }).click();
    await expect(app.getByText("Added.")).toBeVisible();
  });
});

test.describe("empty state", () => {
  test.use({ demoArgs: ["-empty"] });
  test("is friendly", async ({ app }) => {
    await expect(app.getByText("Nothing here yet. Paste a link to get started.").first()).toBeVisible();
    await app.getByRole("link", { name: "Library" }).first().click();
    await expect(app.locator(".view-library").getByText("Nothing here yet. Paste a link to get started.")).toBeVisible();
  });
});

test("theme toggle switches and remembers", async ({ app }) => {
  await app.getByRole("button", { name: /theme/i }).click();
  const first = await app.locator("html").getAttribute("data-theme");
  expect(["light", "dark"]).toContain(first);
  await app.reload();
  await expect(app.locator("html")).toHaveAttribute("data-theme", first!);
});

test("a stale session sends you back to sign in", async ({ app, context }) => {
  await context.clearCookies();
  await expect(app.getByLabel("Password")).toBeVisible({ timeout: 10_000 });
  await expect(app.getByText("You were signed out")).toBeVisible();
});
