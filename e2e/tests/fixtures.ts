import { type ChildProcess, spawn } from "node:child_process";
import { createServer } from "node:net";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { test as base, expect, type Page } from "@playwright/test";

export const PASSWORD = "slynk-demo-pass";
const bin = join(dirname(fileURLToPath(import.meta.url)), "../../bin/slynk-demo");

async function freePort(): Promise<number> {
  return new Promise((resolve) => {
    const s = createServer().listen(0, "127.0.0.1", () => {
      const { port } = s.address() as { port: number };
      s.close(() => resolve(port));
    });
  });
}

type Demo = { url: string };
type Opts = { demoArgs: string[] };

/** Every test gets its own demo server, so tests can change state freely. */
export const test = base.extend<{ demo: Demo; app: Page } & Opts>({
  demoArgs: [[], { option: true }],
  demo: async ({ demoArgs }, use) => {
    const port = await freePort();
    const p: ChildProcess = spawn(bin, ["-listen", `127.0.0.1:${port}`, "-fast", ...demoArgs], { stdio: "ignore" });
    const url = `http://127.0.0.1:${port}`;
    for (let i = 0; i < 100; i++) {
      try {
        if ((await fetch(`${url}/healthz`)).ok) break;
      } catch {
        /* not up yet */
      }
      await new Promise((r) => setTimeout(r, 50));
    }
    await use({ url });
    p.kill();
  },
  /** A page that is already signed in on the home screen. */
  app: async ({ page, demo }, use) => {
    await page.goto(demo.url);
    await signIn(page);
    await use(page);
  },
});

export async function signIn(page: Page, password = PASSWORD) {
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Downloads" })).toBeVisible();
}

export { expect };
