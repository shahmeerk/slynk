// One-off setup of the dev stack's Jellyfin through its API: wizard, admin user, API key, libraries.
// Safe to run again. Writes dev/data/panel.env so the panel picks the API key up.
import { writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "../..");
const JF = process.env.JELLYFIN_URL || "http://127.0.0.1:18096";
const ADMIN = { Name: "admin", Password: "dev-admin-password" };
const client = `Client="Slynk Dev", Device="dev", DeviceId="slynk-dev", Version="1.0.0"`;
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

async function req(method, path, { body, token } = {}) {
  const res = await fetch(JF + path, {
    method,
    headers: { "Content-Type": "application/json", Authorization: `MediaBrowser ${client}${token ? `, Token="${token}"` : ""}` },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  if (!res.ok) throw new Error(`${method} ${path} -> ${res.status} ${text.slice(0, 200)}`);
  return text ? JSON.parse(text) : null;
}

console.log("waiting for Jellyfin…");
let info;
for (let i = 0; i < 120; i++) {
  try {
    info = await req("GET", "/System/Info/Public");
    break;
  } catch {
    await wait(1000);
  }
}
if (!info) throw new Error("Jellyfin did not come up");

if (!info.StartupWizardCompleted) {
  console.log("running the setup wizard");
  await req("POST", "/Startup/Configuration", { body: { UICulture: "en-US", MetadataCountryCode: "US", PreferredMetadataLanguage: "en" } });
  await req("GET", "/Startup/User");
  await req("POST", "/Startup/User", { body: ADMIN });
  await req("POST", "/Startup/RemoteAccess", { body: { EnableRemoteAccess: true, EnableAutomaticPortMapping: false } });
  await req("POST", "/Startup/Complete");
}

const auth = await req("POST", "/Users/AuthenticateByName", { body: { Username: ADMIN.Name, Pw: ADMIN.Password } });
const token = auth.AccessToken;

const findKey = async () => (await req("GET", "/Auth/Keys", { token })).Items?.find((k) => k.AppName === "slynk-dev")?.AccessToken;
let key = await findKey();
if (!key) {
  await req("POST", "/Auth/Keys?app=slynk-dev", { token });
  key = await findKey();
}
if (!key) throw new Error("could not create an API key");

const have = new Set((await req("GET", "/Library/VirtualFolders", { token })).map((f) => f.Name));
for (const [name, type] of [
  ["Movies", "movies"],
  ["TV", "tvshows"],
  ["Other", "homevideos"],
]) {
  if (have.has(name)) continue;
  console.log(`adding library ${name}`);
  await req("POST", `/Library/VirtualFolders?name=${name}&collectionType=${type}&refreshLibrary=false`, {
    token,
    body: { LibraryOptions: { PathInfos: [{ Path: `/media/library/${name}` }], EnableRealtimeMonitor: true, EnableInternetProviders: false } },
  });
}

writeFileSync(join(root, "dev/data/panel.env"), `SLYNK_JELLYFIN_API_KEY=${key}\n`, { mode: 0o600 });
writeFileSync(join(root, "dev/data/jellyfin-admin.json"), JSON.stringify({ url: JF, key }), { mode: 0o600 });
console.log("Jellyfin is ready; API key written to dev/data/panel.env");
