// @ts-check
import { ICONS } from "./icons.js";

/**
 * Tiny element builder. Text is always added as text nodes, never as HTML.
 * @param {string} tag
 * @param {Record<string, any> | null} [props]
 * @param {...any} kids
 * @returns {HTMLElement}
 */
export function h(tag, props, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
    else if (k === "dataset") Object.assign(el.dataset, v);
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  append(el, kids);
  return el;
}

/** @param {Element | DocumentFragment} el @param {any[]} kids */
export function append(el, kids) {
  for (const k of kids.flat(Infinity)) {
    if (k == null || k === false) continue;
    el.append(k instanceof Node ? k : document.createTextNode(String(k)));
  }
}

/** @param {Node} el */
export function clear(el) {
  while (el.firstChild) el.removeChild(el.firstChild);
}

/**
 * A Lucide icon as an inline SVG (decorative unless a label is given).
 * @param {string} name
 * @param {string} [cls]
 */
export function icon(name, cls = "") {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", ("icon " + cls).trim());
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("focusable", "false");
  svg.innerHTML = ICONS[name] || ""; // our own static strings from icons.js
  return /** @type {any} */ (svg);
}

/** Replace an element's text only when it changed (avoids needless DOM work on every poll). */
export function setText(/** @type {Node} */ el, /** @type {string} */ text) {
  if (el.textContent !== text) el.textContent = text;
}

/** Swap an icon inside a button/element, keeping everything else. */
export function setIcon(/** @type {HTMLElement} */ host, /** @type {string} */ name) {
  const cur = host.querySelector("svg.icon");
  if (cur && cur.getAttribute("data-name") === name) return;
  const next = icon(name);
  next.setAttribute("data-name", name);
  if (cur) cur.replaceWith(next);
  else host.prepend(next);
}
