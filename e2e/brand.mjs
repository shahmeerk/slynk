// Generates every brand asset (SVG + PNG + ICO) from code, so they stay consistent.
// Usage: node brand.mjs        (writes ../brand, ../web/public/img and ../docs/images)

import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "@playwright/test";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const dirs = { brand: join(root, "brand"), img: join(root, "web/public/img"), docs: join(root, "docs/images") };
for (const d of Object.values(dirs)) mkdirSync(d, { recursive: true });

const C = { ink: "#0B0D12", violet: "#7C5CFF", teal: "#2EE6C5", text: "#E8ECF3", lightText: "#0F1320" };
const grad = (id) =>
  `<linearGradient id="${id}" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="${C.violet}"/><stop offset="1" stop-color="${C.teal}"/></linearGradient>`;

/**
 * The Slynk icon: two rounded links that interlock into an abstract S, with a play triangle in the
 * open space of the lower link. `id` keeps gradient/mask ids unique when several icons share a page.
 */
function iconBody(id, { stroke = `url(#${id}g)`, play = C.teal, sw = 6, gap = 2.4 } = {}) {
  const top = `<rect x="4" y="9" width="40" height="26" rx="13"/>`;
  const bot = `<rect x="20" y="29" width="40" height="26" rx="13"/>`;
  const cut = (shape, clip) =>
    `<mask id="${id}${clip}" maskUnits="userSpaceOnUse" x="0" y="0" width="64" height="64"><rect width="64" height="64" fill="#fff"/><g clip-path="url(#${id}${clip}c)"><g fill="none" stroke="#000" stroke-width="${sw + gap * 2}">${shape}</g></g></mask>`;
  return `<defs>${grad(id + "g")}
    ${cut(bot, "m1")}${cut(top, "m2")}
    <clipPath id="${id}m1c"><circle cx="22.05" cy="35" r="8.5"/></clipPath><clipPath id="${id}m2c"><circle cx="41.95" cy="29" r="8.5"/></clipPath></defs>
  <g fill="none" stroke="${stroke}" stroke-width="${sw}" stroke-linecap="round">
    <g mask="url(#${id}m1)">${top}</g><g mask="url(#${id}m2)">${bot}</g></g>
  <path d="M41.2 36.4V47.6L50.6 42Z" fill="${play}" stroke="${play}" stroke-width="2" stroke-linejoin="round"/>`;
}
const iconSvg = (id = "i", o) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64" role="img" aria-label="Slynk">${iconBody(id, o)}</svg>\n`;

/** The wordmark: monoline letters, with a custom "y" whose tail curls into a chain-link loop. */
function wordmarkBody(id, text) {
  return `<defs>${grad(id + "w")}</defs><g fill="none" stroke-width="5.6" stroke-linecap="round" stroke-linejoin="round">
  <g stroke="${text}">
   <path d="M19 24.5C17.2 20.8 13.8 18.8 10.4 18.8C6 18.8 3.4 21 3.4 24C3.4 27.8 7.4 28.8 11.2 29.7C15.6 30.7 19.4 32 19.4 35.4C19.4 38.8 15.8 41 11.2 41C7 41 3.8 39.2 2.4 35.6"/>
   <path d="M33 3.5V37.5"/>
   <path d="M47 19V29.5C47 36.5 50.8 40.5 56.4 40.5C62 40.5 66 36.5 66 29.5V19"/>
   <path d="M79 19V40M79 29C79 22.2 83.4 18.8 88.4 18.8C93.8 18.8 96.6 22.4 96.6 28.4V40"/>
   <path d="M107 3.5V40M126 19.5L107.5 32.2M114.4 28.2L127 40"/>
  </g>
  <path d="M66 19V47C66 56 61 61 55 61C48 61 45.5 55.5 48.6 52.2C51 49.8 55.5 51 55.6 54.4" stroke="url(#${id}wg)"/></g>`
    .replace(`id="${id}wg"`, "")
    .replace(`url(#${id}wg)`, `url(#${id}wg)`);
}
const wordmarkSvg = (id, text) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-4 -3 138 70" role="img" aria-label="slynk"><defs>${grad(id + "wg")}</defs>${wordmarkBody(id, text).replace(/<defs>.*?<\/defs>/, "")}</svg>\n`;
const logoSvg = (id, text) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-2 -4 206 72" role="img" aria-label="Slynk">
  <g transform="translate(0 -2) scale(.95)">${iconBody(id + "i")}</g>
  <g transform="translate(68 0)"><defs>${grad(id + "wg")}</defs>${wordmarkBody(id, text).replace(/<defs>.*?<\/defs>/, "")}</g></svg>\n`;

const files = {
  "icon.svg": iconSvg("a"),
  "icon-mono-light.svg": iconSvg("b", { stroke: "#fff", play: "#fff" }),
  "icon-mono-dark.svg": iconSvg("c", { stroke: C.ink, play: C.ink }),
  "wordmark.svg": wordmarkSvg("d", C.text),
  "wordmark-on-light.svg": wordmarkSvg("e", C.lightText),
  "logo.svg": logoSvg("f", C.text),
  "logo-on-light.svg": logoSvg("g", C.lightText),
};
for (const [n, s] of Object.entries(files)) writeFileSync(join(dirs.brand, n), s);
writeFileSync(join(dirs.img, "icon.svg"), files["icon.svg"]);
writeFileSync(join(dirs.img, "logo.svg"), files["logo.svg"]);

// ---------- Rasters
const work = mkdtempSync(join(tmpdir(), "slynk-brand-"));
const fonts = join(root, "web/public/fonts");
const fontCss = `@font-face{font-family:"Space Grotesk";src:url("file://${fonts}/space-grotesk-latin-wght-normal.woff2");font-weight:300 700}
@font-face{font-family:"Inter";src:url("file://${fonts}/inter-latin-wght-normal.woff2");font-weight:100 900}
@font-face{font-family:"JetBrains Mono";src:url("file://${fonts}/jetbrains-mono-latin-wght-normal.woff2");font-weight:100 800}`;
const browser = await chromium.launch();

async function shot(html, w, h, file, { transparent = false } = {}) {
  const page = await browser.newPage({ viewport: { width: w, height: h } });
  const f = join(work, "p.html");
  writeFileSync(
    f,
    `<!doctype html><meta charset=utf-8><style>${fontCss}html,body{margin:0;width:${w}px;height:${h}px;${transparent ? "" : `background:${C.ink};`}overflow:hidden}</style>${html}`,
  );
  await page.goto("file://" + f);
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: file, omitBackground: transparent });
  await page.close();
}
const inline = (svg, w, h, extra = "") => svg.replace("<svg ", `<svg style="width:${w}px;height:${h}px;${extra}" `);

const squareIcon = (size, { pad, radius, bg = C.ink }) => {
  const inner = Math.round(size * (1 - pad * 2));
  return `<div style="width:${size}px;height:${size}px;background:${bg};border-radius:${radius}px;display:grid;place-items:center">${inline(iconSvg("r" + size + pad), inner, inner)}</div>`;
};
const pngs = [
  [`favicon-16.png`, 16, { pad: 0.04, radius: 0, bg: "transparent" }, true],
  [`favicon-32.png`, 32, { pad: 0.04, radius: 0, bg: "transparent" }, true],
  [`favicon-48.png`, 48, { pad: 0.04, radius: 0, bg: "transparent" }, true],
  [`apple-touch-icon.png`, 180, { pad: 0.17, radius: 0 }],
  [`icon-192.png`, 192, { pad: 0.14, radius: 42 }, true],
  [`icon-512.png`, 512, { pad: 0.14, radius: 112 }, true],
  [`icon-maskable-192.png`, 192, { pad: 0.22, radius: 0 }],
  [`icon-maskable-512.png`, 512, { pad: 0.22, radius: 0 }],
];
for (const [name, size, o, transparent] of pngs) await shot(squareIcon(size, o), size, size, join(dirs.img, name), { transparent: !!transparent });

// favicon.ico: PNG-compressed entries for 16, 32 and 48
const { readFileSync } = await import("node:fs");
const entries = [16, 32, 48].map((s) => readFileSync(join(dirs.img, `favicon-${s}.png`)));
const head = Buffer.alloc(6 + 16 * entries.length);
head.writeUInt16LE(0, 0);
head.writeUInt16LE(1, 2);
head.writeUInt16LE(entries.length, 4);
let off = head.length;
entries.forEach((buf, i) => {
  const s = [16, 32, 48][i],
    p = 6 + i * 16;
  head.writeUInt8(s, p);
  head.writeUInt8(s, p + 1);
  head.writeUInt16LE(1, p + 4);
  head.writeUInt16LE(32, p + 6);
  head.writeUInt32LE(buf.length, p + 8);
  head.writeUInt32LE(off, p + 12);
  off += buf.length;
});
writeFileSync(join(dirs.img, "favicon.ico"), Buffer.concat([head, ...entries]));

// Social preview (GitHub wants 1280x640) and the README hero
const glow = `background:radial-gradient(700px 420px at 88% -10%,rgba(124,92,255,.32),transparent 65%),radial-gradient(560px 380px at -5% 110%,rgba(46,230,197,.20),transparent 65%),${C.ink}`;
const pills = ["VPN kill switch", "Jellyfin on your TV", "Self-hosted", "Open source"]
  .map((t) => `<span style="padding:10px 20px;border-radius:999px;border:1px solid #2A3140;background:#151922;color:#E8ECF3;font:500 22px Inter">${t}</span>`)
  .join("");
const hero = (
  w,
  h,
  scale,
) => `<div style="width:${w}px;height:${h}px;${glow};display:flex;flex-direction:column;justify-content:center;padding:0 ${80 * scale}px;box-sizing:border-box;gap:${28 * scale}px;position:relative">
  ${inline(logoSvg("hero", C.text), 420 * scale, 146 * scale)}
  <div style="font:600 ${52 * scale}px/1.1 'Space Grotesk';letter-spacing:-.02em;color:#E8ECF3">Grab it. Stream it. <span style="background:linear-gradient(135deg,#7C5CFF,#2EE6C5);-webkit-background-clip:text;color:transparent">Stay private.</span></div>
  <div style="font:400 ${24 * scale}px/1.4 Inter;color:#8A93A6;max-width:${760 * scale}px">Download torrents through a VPN with a kill switch, and stream them to your TV with Jellyfin. Calm, private, self-hosted.</div>
  <div style="display:flex;gap:12px;flex-wrap:wrap;margin-top:${6 * scale}px">${pills}</div></div>`;
await shot(hero(1280, 640, 1), 1280, 640, join(dirs.brand, "social-preview.png"));
await shot(hero(1280, 640, 1), 1280, 640, join(dirs.docs, "hero.png"));
await browser.close();
console.log("brand assets written");
