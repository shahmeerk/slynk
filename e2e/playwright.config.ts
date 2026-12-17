import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "./tests",
  timeout: 45_000,
  expect: { timeout: 8_000 },
  fullyParallel: true,
  workers: process.env.CI ? 2 : 4,
  reporter: [["list"]],
  use: { ...devices["Desktop Chrome"], trace: "retain-on-failure" },
  projects: [
    // Fast: the real panel + front end against in-memory fakes (no Docker). Runs in CI too.
    { name: "demo", testMatch: /ui\..*\.spec\.ts/ },
    // Slow: the real panel against real qBittorrent + Jellyfin containers. Start with `make dev-stack` first.
    { name: "stack", testMatch: /stack\..*\.spec\.ts/, fullyParallel: false, workers: 1, timeout: 240_000 },
  ],
});
