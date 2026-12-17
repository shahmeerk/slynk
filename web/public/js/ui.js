// @ts-check
import { clear, h, icon } from "./dom.js";

/** @type {HTMLElement | null} */
let toastHost = null;
export function mountToasts(/** @type {HTMLElement} */ host) {
  toastHost = host;
}

/**
 * @param {string} message
 * @param {"ok" | "bad" | "info"} [kind]
 */
export function toast(message, kind = "info") {
  if (!toastHost) return;
  const el = h("div", { class: `toast ${kind}` }, icon(kind === "bad" ? "circle-alert" : kind === "ok" ? "check" : "info"), h("span", null, message));
  toastHost.append(el);
  setTimeout(() => el.remove(), kind === "bad" ? 8000 : 4500);
}

/**
 * Ask the user to confirm something. Resolves with { ok, checked }.
 * @param {{ title: string, body: string, confirm: string, danger?: boolean, checkbox?: { label: string, checked: boolean } }} o
 * @returns {Promise<{ ok: boolean, checked: boolean }>}
 */
export function confirmDialog(o) {
  return new Promise((resolve) => {
    /** @type {HTMLInputElement | null} */
    let box = null;
    const dlg = /** @type {HTMLDialogElement} */ (h("dialog", { "aria-labelledby": "dlg-title", "aria-describedby": "dlg-body" }));
    const cancel = h("button", { class: "btn ghost", type: "button", onclick: () => dlg.close("cancel") }, "Cancel");
    const ok = h("button", { class: `btn ${o.danger ? "danger" : "primary"}`, type: "button", onclick: () => dlg.close("ok") }, o.confirm);
    dlg.append(h("h2", { id: "dlg-title" }, o.title), h("p", { id: "dlg-body", class: "muted" }, o.body));
    if (o.checkbox) {
      box = /** @type {HTMLInputElement} */ (h("input", { type: "checkbox", id: "dlg-check" }));
      box.checked = o.checkbox.checked;
      dlg.append(h("label", { class: "check", for: "dlg-check" }, box, o.checkbox.label));
    }
    dlg.append(h("div", { class: "actions" }, cancel, ok));
    dlg.addEventListener("close", () => {
      resolve({ ok: dlg.returnValue === "ok", checked: !!box?.checked });
      dlg.remove();
    });
    document.body.append(dlg);
    dlg.showModal();
    (o.danger ? cancel : ok).focus(); // never default-focus a destructive button
  });
}

/**
 * Play a library item in the browser.
 * @param {{ id: string, title: string, videos: { path: string, playable: boolean }[], isDir: boolean }} e
 */
export function previewDialog(e) {
  const vids = e.videos.filter((v) => v.playable);
  const dlg = /** @type {HTMLDialogElement} */ (h("dialog", { class: "wide", "aria-label": `Preview of ${e.title}` }));
  const video = /** @type {HTMLVideoElement} */ (h("video", { controls: true, playsinline: true, preload: "metadata" }));
  const msg = h("p", { class: "muted", role: "status", style: "margin-top:12px" });
  const picks = h("div", { class: "vid-pick" });
  /** @param {{ path: string }} v */
  const play = (v) => {
    msg.textContent = "";
    video.src = `/api/library/${encodeURIComponent(e.id)}/stream?file=${encodeURIComponent(e.isDir ? v.path : "")}`;
    video.play().catch(() => {
      /* autoplay may be blocked; controls remain */
    });
    for (const b of picks.children) b.setAttribute("aria-pressed", String(b.getAttribute("data-path") === v.path));
  };
  video.addEventListener("error", () => {
    msg.textContent = "This browser can't play that format. Use Watch on TV instead, Jellyfin converts it for you.";
  });
  if (vids.length > 1)
    for (const v of vids)
      picks.append(
        h("button", { class: "btn small", type: "button", "data-path": v.path, "aria-pressed": "false", onclick: () => play(v) }, v.path.split("/").pop()),
      );
  const close = h("button", { class: "btn ghost small", type: "button", onclick: () => dlg.close() }, icon("x"), "Close");
  dlg.append(h("div", { class: "card-head" }, h("h2", null, e.title), close), video, msg, picks);
  dlg.addEventListener("close", () => {
    video.pause();
    video.removeAttribute("src");
    video.load();
    dlg.remove();
  });
  document.body.append(dlg);
  dlg.showModal();
  if (vids[0]) play(vids[0]);
}

export { clear };
