#!/usr/bin/env node
// Checks that Slynk's text/background colour pairs meet WCAG 2.2 AA (4.5:1 text, 3:1 UI).
// Reads the tokens straight from web/public/css/tokens.css so the check can't drift.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const css = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "../web/public/css/tokens.css"), "utf8");

function block(selector) {
  const i = css.indexOf(selector);
  if (i < 0) throw new Error(`no ${selector}`);
  return css.slice(css.indexOf("{", i) + 1, css.indexOf("}", i));
}
function vars(...selectors) {
  const out = {};
  for (const s of selectors) for (const m of block(s).matchAll(/--([\w-]+):\s*([^;]+);/g)) out[m[1]] = m[2].trim();
  return out;
}
const base = vars(":root {");
const themes = {
  light: { ...base, ...vars(':root, :root[data-theme="light"]') },
  dark: { ...base, ...vars(':root[data-theme="dark"]') },
};

function resolve(v, t) {
  const m = v.match(/^var\(--([\w-]+)\)$/);
  return m ? resolve(t[m[1]], t) : v;
}
const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255);
const lin = (c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
const lum = (hex) => {
  const [r, g, b] = rgb(hex).map(lin);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a, b) => {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
};
const mix = (fg, bg, a) =>
  "#" +
  rgb(fg)
    .map((c, i) =>
      Math.round((c * a + rgb(bg)[i] * (1 - a)) * 255)
        .toString(16)
        .padStart(2, "0"),
    )
    .join("");

// [foreground token, background token, minimum ratio, what it is]
const pairs = [
  ["text", "bg", 4.5, "body text"],
  ["text", "surface", 4.5, "text on cards"],
  ["text", "raised", 4.5, "text on raised"],
  ["muted", "bg", 4.5, "muted text"],
  ["muted", "surface", 4.5, "muted on cards"],
  ["muted", "raised", 4.5, "muted on raised"],
  ["accent-text", "surface", 4.5, "accent links"],
  ["accent-text", "bg", 4.5, "accent links on page"],
  ["ok-text", "surface", 4.5, "success text"],
  ["ok-text", "bg", 4.5, "success text on page"],
  ["warn-text", "surface", 4.5, "warning text"],
  ["bad-text", "surface", 4.5, "danger text"],
  ["bad-text", "bg", 4.5, "danger text on page"],
  ["on-accent", "accent-fill", 4.5, "primary button text"],
  ["on-accent", "accent-fill-hover", 4.5, "primary button text, hovered"],
  ["accent-text", "raised", 4.5, "links on raised"],
  ["on-danger", "danger-fill", 4.5, "text on danger button"],
  ["accent", "bg", 3, "focus ring / icons (UI 3:1)"],
  ["accent", "surface", 3, "accent UI on cards"],
  ["ok", "surface", 3, "teal UI on cards"],
  ["bad", "surface", 3, "red UI on cards"],
  ["control", "surface", 3, "input borders (UI 3:1)"],
  ["control", "bg", 3, "input borders on page"],
  ["line", "bg", 1, "(decorative line, no minimum)"],
];

let failed = 0;
for (const [name, t] of Object.entries(themes)) {
  console.log(`\n${name} theme`);
  for (const [fg, bg, min, what] of pairs) {
    const f = resolve(t[fg] ?? t[fg.replace("on-", "")] ?? "", t),
      b = resolve(t[bg], t);
    if (!/^#/.test(f) || !/^#/.test(b)) {
      console.log(`  ?  ${what}: cannot resolve ${fg}/${bg}`);
      failed++;
      continue;
    }
    const r = ratio(f, b);
    const ok = r >= min;
    if (!ok) failed++;
    console.log(`  ${ok ? "ok" : "FAIL"}  ${r.toFixed(2).padStart(5)}:1  (min ${min})  ${what}  ${f} on ${b}`);
  }
  // translucent status track colours still need the label on top to pass
  for (const [track, label] of [
    ["track-ok", "ok-text"],
    ["track-bad", "bad-text"],
    ["track-wait", "warn-text"],
  ]) {
    const m = t[track].match(/rgb\((\d+) (\d+) (\d+) \/ ([\d.]+)\)/);
    const hex = "#" + [1, 2, 3].map((i) => Number(m[i]).toString(16).padStart(2, "0")).join("");
    const bg = mix(hex, resolve(t.surface, t), Number(m[4]));
    const r = ratio(resolve(t[label], t), bg);
    if (r < 4.5) failed++;
    console.log(`  ${r >= 4.5 ? "ok" : "FAIL"}  ${r.toFixed(2).padStart(5)}:1  (min 4.5)  ${label} on ${track}`);
  }
}
console.log(failed ? `\n${failed} pair(s) below AA` : "\nAll pairs meet WCAG AA");
process.exit(failed ? 1 : 0);
