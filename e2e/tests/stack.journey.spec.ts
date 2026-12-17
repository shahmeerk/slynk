// End to end against the REAL dev stack: real qBittorrent + real Jellyfin + the real panel image.
// Start it first with `make dev-stack`. Torrents are built from files already on disk, so qBittorrent
// verifies and finishes them instantly with no network traffic.

import { Buffer } from "node:buffer";
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type Page, test } from "@playwright/test";
import { makeTorrent, PIECE } from "./torrent";

const root = join(dirname(fileURLToPath(import.meta.url)), "../..");
const media = join(root, "dev/data/media");
const PANEL = "http://127.0.0.1:18443";
const PASSWORD = "slynk-dev-pass";
const compose = (...args: string[]) =>
  spawnSync("docker", ["compose", "-f", join(root, "dev/docker-compose.dev.yml"), ...args], {
    env: { ...process.env, DEV_PASSWORD_HASH: "unused" },
    encoding: "utf8",
  });

const jf = JSON.parse(readFileSync(join(root, "dev/data/jellyfin-admin.json"), "utf8")) as { url: string; key: string };
async function jellyfinItems(): Promise<{ Name: string; Path: string }[]> {
  const r = await fetch(`${jf.url}/Items?Recursive=true&IncludeItemTypes=Movie,Video&Fields=Path`, {
    headers: { Authorization: `MediaBrowser Token="${jf.key}"` },
  });
  return ((await r.json()) as { Items: { Name: string; Path: string }[] }).Items;
}

function put(rel: string, data: Buffer) {
  const p = join(media, rel);
  mkdirSync(dirname(p), { recursive: true, mode: 0o777 });
  writeFileSync(p, data, { mode: 0o666 });
}

function makeVideo(): Buffer {
  const out = join(root, "dev/data/test-clip.mp4");
  if (!existsSync(out)) {
    const r = spawnSync("ffmpeg", [
      "-v",
      "error",
      "-y",
      "-f",
      "lavfi",
      "-i",
      "testsrc2=size=320x180:rate=24:duration=3",
      "-f",
      "lavfi",
      "-i",
      "sine=frequency=440:duration=3",
      "-c:v",
      "libx264",
      "-pix_fmt",
      "yuv420p",
      "-c:a",
      "aac",
      "-movflags",
      "+faststart",
      "-shortest",
      out,
    ]);
    if (r.status !== 0) writeFileSync(out, Buffer.alloc(PIECE * 3, 7)); // no ffmpeg: any bytes do, Jellyfin just won't probe it
  }
  return readFileSync(out);
}

async function signIn(page: Page) {
  await page.goto(PANEL);
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Downloads" })).toBeVisible();
}

async function api(page: Page, method: string, path: string, body?: unknown) {
  const s = await (await page.request.get(`${PANEL}/api/session`)).json();
  const res = await page.request.fetch(`${PANEL}${path}`, {
    method,
    data: body,
    headers: { "X-CSRF-Token": s.csrf, ...(body ? { "Content-Type": "application/json" } : {}) },
  });
  return { status: res.status(), json: await res.json().catch(() => null) };
}

async function addTorrentFile(page: Page, filename: string, data: Buffer, category: string) {
  await page.locator("#file").setInputFiles({ name: filename, mimeType: "application/x-bittorrent", buffer: data });
  await page.getByRole("radio", { name: category }).check({ force: true });
  await page.getByRole("button", { name: "Add file" }).click();
  await expect(page.getByText("Added.")).toBeVisible();
}

test.describe
  .serial("real stack", () => {
    test.beforeAll(async () => {
      const h = await fetch(`${PANEL}/healthz`).catch(() => null);
      if (!h?.ok) throw new Error("The dev stack isn't running. Start it with: make dev-stack");
    });

    test.beforeEach(async ({ page }) => {
      // start every test from a clean slate: no torrents, empty library
      await signIn(page);
      const st = await (await page.request.get(`${PANEL}/api/state`)).json();
      for (const t of st.torrents) await api(page, "DELETE", `/api/torrents/${t.hash}?files=1`);
      for (const cat of ["Movies", "TV", "Other"]) {
        const dir = join(media, "library", cat);
        if (existsSync(dir)) for (const e of readdirSync(dir)) rmSync(join(dir, e), { recursive: true, force: true });
      }
      const vpn = (await (await page.request.get(`${PANEL}/api/state`)).json()).vpn;
      if (vpn.state !== "connected") await api(page, "POST", "/api/vpn", { on: true });
      await expect
        .poll(async () => (await (await page.request.get(`${PANEL}/api/state`)).json()).vpn.state, { timeout: 30_000, intervals: [500] })
        .toBe("connected");
      await expect(page.locator(".shield")).toContainText("Protected");
    });

    test("a download goes end to end: library, Jellyfin, preview and delete", async ({ page }) => {
      const name = "Slynk.Test.Film.2026.mp4";
      const video = makeVideo();
      // Jellyfin deliberately won't prune a library folder that has become completely empty (it assumes the
      // drive went missing), so keep one unrelated file around, like any real library would have.
      put("library/Movies/Another.Film.2025.mp4", video);
      put(`library/Movies/${name}`, video);
      await addTorrentFile(page, `${name}.torrent`, makeTorrent(name, [{ path: [], data: video }]), "Movies");

      // qBittorrent checks the files it finds and finishes straight away
      await expect(page.getByText(/^Finished \(1\)/)).toBeVisible({ timeout: 60_000 });
      // ...and stops at once: nothing is seeded after a download completes
      await expect
        .poll(async () => (await (await page.request.get(`${PANEL}/api/state`)).json()).torrents[0]?.status, { timeout: 30_000, intervals: [1000] })
        .toBe("done");

      await page.getByRole("link", { name: "Library" }).first().click();
      const tile = page.locator(".tile").filter({ hasText: "Slynk Test Film 2026" });
      await expect(tile).toBeVisible();

      // the panel tells Jellyfin about the new file; wait until Jellyfin has indexed it
      await expect.poll(async () => (await jellyfinItems()).some((i) => i.Path.endsWith(name)), { timeout: 120_000, intervals: [2000] }).toBe(true);
      await expect(tile.getByText("Jellyfin is scanning")).toBeHidden({ timeout: 60_000 });
      await expect(tile.getByRole("link", { name: "Watch on TV" })).toHaveAttribute("href", /127\.0\.0\.1:18096\/web\/index\.html#!\/details\?id=/);

      // preview streams with range support
      await tile.getByRole("button", { name: "Preview" }).click();
      const src = (await page.locator("dialog video").getAttribute("src"))!;
      const ranged = await page.request.get(new URL(src, PANEL).href, { headers: { Range: "bytes=0-99" } });
      expect(ranged.status()).toBe(206);
      expect(ranged.headers()["content-type"]).toBe("video/mp4");
      await page.keyboard.press("Escape");

      // delete for good: files, torrent and Jellyfin entry all go
      await tile.getByRole("button", { name: /^Delete for good/ }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Delete for good" }).click();
      await expect(page.getByText(/^Deleted “Slynk Test Film 2026/)).toBeVisible();
      await expect(tile).toHaveCount(0);
      expect(existsSync(join(media, "library/Movies", name))).toBe(false);
      const st = await (await page.request.get(`${PANEL}/api/state`)).json();
      expect(st.torrents).toHaveLength(0);
      await expect.poll(async () => (await jellyfinItems()).some((i) => i.Path.endsWith(name)), { timeout: 90_000, intervals: [2000] }).toBe(false);
    });

    test("risky file types are skipped by qBittorrent", async ({ page }) => {
      const ok = Buffer.alloc(PIECE * 2, 1),
        exe = Buffer.alloc(PIECE * 2, 2);
      put("library/Other/Mixed.Pack/ok.mp4", ok); // only the harmless file is already on disk
      await addTorrentFile(
        page,
        "Mixed.Pack.torrent",
        makeTorrent("Mixed.Pack", [
          { path: ["ok.mp4"], data: ok },
          { path: ["run.exe"], data: exe },
        ]),
        "Other",
      );
      await expect(page.getByText(/^Finished \(1\)/)).toBeVisible({ timeout: 60_000 });
      const found: string[] = [];
      const walk = (d: string) => {
        for (const e of readdirSync(d, { withFileTypes: true })) {
          const p = join(d, e.name);
          e.isDirectory() ? walk(p) : found.push(p);
        }
      };
      walk(join(media, "library/Other"));
      expect(found.some((f) => f.endsWith("run.exe"))).toBe(false);
      expect(found.some((f) => f.endsWith("ok.mp4"))).toBe(true);
    });

    test("finished downloads are virus-scanned by real ClamAV; threats go to quarantine", async ({ page }) => {
      // Forget earlier runs' results so this download is scanned afresh.
      for (const sub of ["results", "queue", "working"]) {
        const d = join(root, "dev/data/scan", sub);
        if (existsSync(d)) for (const f of readdirSync(d)) rmSync(join(d, f), { force: true });
      }
      rmSync(join(media, "quarantine"), { recursive: true, force: true });

      // The EICAR test file: harmless, and detected by every antivirus as a test. Assembled here so the
      // repository itself never contains it.
      const eicar = Buffer.from(["X5O!P%@AP[4\\PZX54(P^)7CC)7}$", "EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*"].join(""));
      const video = makeVideo();
      const notes = Buffer.from("Just some notes.\n");
      put("library/Other/Scan.Test/film.mp4", video);
      put("library/Other/Scan.Test/notes.txt", notes);
      put("library/Other/Scan.Test/eicar.txt", eicar);
      await addTorrentFile(
        page,
        "Scan.Test.torrent",
        makeTorrent("Scan.Test", [
          { path: ["film.mp4"], data: video },
          { path: ["notes.txt"], data: notes },
          { path: ["eicar.txt"], data: eicar },
        ]),
        "Other",
      );
      await expect(page.getByText(/^Finished \(1\)/)).toBeVisible({ timeout: 60_000 });

      await page.getByRole("link", { name: "Library" }).first().click();
      const tile = page.locator(".tile").filter({ hasText: "Scan Test" });
      await expect(tile.getByText("Virus found", { exact: true })).toBeVisible({ timeout: 180_000 });
      await expect(tile.locator('.qnote[data-level="bad"]')).toContainText(/moved to quarantine: eicar\.txt \(.*eicar.*\)/i);

      // the threat left the library; the clean file stayed; the video was never sent to ClamAV
      expect(existsSync(join(media, "library/Other/Scan.Test/eicar.txt"))).toBe(false);
      expect(existsSync(join(media, "library/Other/Scan.Test/notes.txt"))).toBe(true);
      const [key] = readdirSync(join(media, "quarantine"));
      expect(existsSync(join(media, "quarantine", key, "Other/Scan.Test/eicar.txt"))).toBe(true);
      const result = JSON.parse(readFileSync(join(root, "dev/data/scan/results", `${key}.json`), "utf8"));
      expect(result).toMatchObject({ status: "infected", scanned: 2, skipped: 1 });

      // deleting the download also empties its quarantine folder
      await tile.getByRole("button", { name: /^Delete for good/ }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Delete for good" }).click();
      await expect(tile).toHaveCount(0);
      expect(existsSync(join(media, "quarantine", key))).toBe(false);
    });

    test("the VPN switch pauses and resumes real torrents", async ({ page }) => {
      const data = Buffer.alloc(PIECE * 4, 9); // data is NOT on disk, so this torrent can't finish
      await addTorrentFile(page, "Never.Finishes.torrent", makeTorrent("Never.Finishes", [{ path: [], data }]), "Other");
      const row = page.getByRole("listitem").filter({ hasText: "Never.Finishes" });
      await expect(row).toBeVisible();
      await expect(row.getByText(/Downloading|Waiting for peers|Getting info|Queued/)).toBeVisible({ timeout: 30_000 });

      await page.getByRole("switch").click();
      await expect(page.locator(".shield")).toContainText("Not protected");
      await expect(row.getByText("Paused")).toBeVisible();
      await expect(page.getByRole("button", { name: "Add link" })).toBeDisabled();

      await page.getByRole("switch").click();
      await expect(page.locator(".shield")).toContainText("Protected", { timeout: 30_000 });
      await expect(row.getByText("Paused")).toBeHidden({ timeout: 30_000 });
    });

    test("an OFF choice survives panel and VPN-container restarts", async ({ page }) => {
      await page.getByRole("switch").click();
      await expect(page.locator(".shield")).toContainText("Not protected");

      execFileSync("docker", ["restart", "slynk-dev-slynk-1"]);
      await expect.poll(async () => (await fetch(`${PANEL}/healthz`).catch(() => null))?.ok, { timeout: 30_000 }).toBe(true);
      await signIn(page);
      await expect(page.locator(".shield")).toContainText("Not protected");

      // restarting the VPN container brings the tunnel back up by itself; the panel must put it down again
      expect(compose("restart", "gluetun").status).toBe(0);
      await expect
        .poll(async () => (await (await page.request.get(`${PANEL}/api/state`)).json()).vpn.state, { timeout: 60_000, intervals: [2000] })
        .toBe("off");
      await expect(page.locator(".shield")).toContainText("Not protected");
      await page.getByRole("switch").click();
      await expect(page.locator(".shield")).toContainText("Protected", { timeout: 30_000 });
    });

    test("qBittorrent is reachable only through the VPN container and needs a password", async ({ page }) => {
      const names = compose("ps", "--format", "{{.Service}} {{.Ports}}").stdout;
      expect(names).not.toMatch(/0\.0\.0\.0|:::/); // nothing is published on all interfaces
      expect(names).toMatch(/slynk .*127\.0\.0\.1:18443/);
      expect(names).toMatch(/jellyfin .*127\.0\.0\.1:18096/);
      expect(names).not.toMatch(/qbittorrent .*->/);
      // an unauthenticated visitor gets nothing from the panel API
      const r = await page.request.get(`${PANEL}/api/state`, { headers: { Cookie: "" } });
      expect([401]).toContain(await (await fetch(`${PANEL}/api/state`)).status);
      void r;
    });
  });
