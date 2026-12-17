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

const C = { ink: "#0B0D12", brand: "#1B1240", lilac: "#BBA7FF", violet: "#7C5CFF", teal: "#2EE6C5", text: "#E8ECF3", lightText: "#1B1240" };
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

/**
 * The wordmark: heavy, rounded, forward-leaning lowercase built from strokes. Tall x-height and open counters keep it
 * readable at favicon sizes. The "y" has a plain straight tail and carries the brand gradient.
 */
function wordmarkBody(id, text) {
  return `<defs><linearGradient id="${id}yg" gradientUnits="userSpaceOnUse" x1="66" y1="14" x2="78" y2="60"><stop offset="0" stop-color="${C.violet}"/><stop offset="1" stop-color="${C.teal}"/></linearGradient></defs><g transform="translate(0 47.5) skewX(-11) translate(0 -47.5)" fill="none" stroke-width="8.4" stroke-linecap="round" stroke-linejoin="round">
  <g stroke="${text}">
   <path d="M24 21.5C22.2 18 19 15.7 14.5 15.7C9.5 15.7 6.6 18.2 6.6 22C6.6 26.2 10.5 27.5 15 28.7C19.8 30 23.5 31.8 23.5 36C23.5 40.6 19.5 43.3 14.5 43.3C9.8 43.3 6.4 41.2 5 37.3"/>
   <path d="M37 4.2V43.3"/>
   <path d="M51 16V29.5C51 38 55 43.3 61.5 43.3C68 43.3 72 38 72 29.5V16"/>
   <path d="M86 16V43.3M86 27.5C86 19.7 90.5 15.7 96.5 15.7C102.5 15.7 106 19.7 106 26.5V43.3"/>
   <path d="M118 4.2V43.3M137 17.5L119 31.2M126.5 27.2L139 43.3"/>
  </g>
  <path d="M72 16V58" stroke="url(#${id}yg)"/></g>`;
}
const wordmarkSvg = (id, text) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-6 -5 156 72" role="img" aria-label="slynk">${wordmarkBody(id, text)}</svg>\n`;
const logoSvg = (id, text) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-3 -5 220 72" role="img" aria-label="Slynk">
  <g transform="translate(0 -3) scale(.86)">${iconBody(id + "i")}</g>
  <g transform="translate(64 0)">${wordmarkBody(id, text)}</g></svg>\n`;

const files = {
  "icon.svg": iconSvg("a"),
  "icon-mono-light.svg": iconSvg("b", { stroke: "#fff", play: "#fff" }),
  "icon-mono-dark.svg": iconSvg("c", { stroke: C.brand, play: C.brand }),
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

async function shot(html, w, h, file, { transparent = false, bg = C.ink } = {}) {
  const page = await browser.newPage({ viewport: { width: w, height: h } });
  const f = join(work, "p.html");
  writeFileSync(
    f,
    `<!doctype html><meta charset=utf-8><style>${fontCss}html,body{margin:0;width:${w}px;height:${h}px;${transparent ? "" : `background:${bg};`}overflow:hidden}</style>${html}`,
  );
  await page.goto("file://" + f);
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: file, omitBackground: transparent });
  await page.close();
}
const inline = (svg, w, h, extra = "") => svg.replace("<svg ", `<svg style="width:${w}px;height:${h}px;${extra}" `);

// App icons: the mark in brand ink on the lilac accent. Favicons stay transparent with the gradient mark.
const squareIcon = (size, { pad, radius, bg = C.lilac }) => {
  const inner = Math.round(size * (1 - pad * 2));
  const icon = bg === "transparent" ? iconSvg("r" + size + pad) : iconSvg("r" + size + pad, { stroke: C.brand, play: "#fff" });
  return `<div style="width:${size}px;height:${size}px;background:${bg};border-radius:${radius}px;display:grid;place-items:center">${inline(icon, inner, inner)}</div>`;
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
for (const [name, size, o, transparent] of pngs) await shot(squareIcon(size, o), size, size, join(dirs.img, name), { transparent: !!transparent, bg: C.lilac });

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

// Social preview (GitHub wants 1280x640) and the README hero, in light and dark
const T = {
  light: { bg: "#FFFFFF", text: C.brand, muted: "#5B5675", pill: "#EBE7F8", pillText: C.brand, accent: "#5636D6", logo: C.brand },
  dark: { bg: C.ink, text: "#E8ECF3", muted: "#8A93A6", pill: "#1E2430", pillText: "#E8ECF3", accent: "#A995FF", logo: C.text },
};
const hero = (t) => {
  const pills = ["VPN kill switch", "Jellyfin on your TV", "Self-hosted", "Open source"]
    .map((x) => `<span style="padding:10px 18px;border-radius:999px;background:${t.pill};color:${t.pillText};font:600 20px Inter">${x}</span>`)
    .join("");
  return `<div style="width:1280px;height:640px;background:${t.bg};position:relative;overflow:hidden;box-sizing:border-box;padding:72px 80px;display:flex;flex-direction:column;justify-content:center;gap:30px">
  <div style="position:absolute;right:-70px;top:50%;margin-top:-250px;width:500px;height:500px;border-radius:140px;background:${C.lilac};transform:rotate(-7deg);display:grid;place-items:center">
    ${inline(iconSvg("hero", { stroke: C.brand, play: "#fff" }), 300, 300, "transform:rotate(7deg)")}
  </div>
  ${inline(logoSvg("herol", t.logo), 420, 138, "margin:-14px 0 -8px -6px")}
  <div style="font:700 80px/1 'Space Grotesk';letter-spacing:-.045em;color:${t.text};max-width:760px">Grab it. Stream it. <span style="color:${t.accent}">Stay private.</span></div>
  <div style="font:400 26px/1.4 Inter;color:${t.muted};max-width:640px">Download torrents through a VPN with a kill switch, and stream them to your TV with Jellyfin.</div>
  <div style="display:flex;gap:12px;flex-wrap:wrap;max-width:760px">${pills}</div></div>`;
};
await shot(hero(T.light), 1280, 640, join(dirs.brand, "social-preview.png"), { bg: T.light.bg });
await shot(hero(T.dark), 1280, 640, join(dirs.brand, "social-preview-dark.png"), { bg: T.dark.bg });
await shot(hero(T.light), 1280, 640, join(dirs.docs, "hero.png"), { bg: T.light.bg });
await shot(hero(T.dark), 1280, 640, join(dirs.docs, "hero-dark.png"), { bg: T.dark.bg });
await browser.close();
console.log("brand assets written");
