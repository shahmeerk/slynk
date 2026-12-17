// @ts-check

import { api } from "./api.js";
import { clear, h, icon, setText } from "./dom.js";
import { ago, bytes, initial } from "./format.js";
import { confirmDialog, previewDialog, toast } from "./ui.js";

/** @typedef {{ id: string, name: string, title: string, category: string, size: number, added: string, isDir: boolean, videos: { path: string, size: number, playable: boolean }[], flagged: string[], fileCount: number, poster?: string, inJellyfin: boolean, jellyfinUrl?: string, quality?: Quality, scan?: Scan }} Entry */
/** @typedef {{ state: "queued" | "scanning" | "offline" | "clean" | "infected" | "error", scanned?: number, skipped?: number, threats?: { file: string, signature: string }[], error?: string }} Scan */
/** @typedef {{ badges: string[], notes?: { level: "ok" | "info" | "warn", text: string }[] }} Quality */

export function createLibrary(/** @type {() => Promise<void>} */ refreshState) {
  const grid = h("ul", { class: "grid", "aria-label": "Library" });
  const count = h("p", { class: "muted" });
  const empty = h(
    "div",
    { class: "empty card", hidden: true },
    icon("film", "big"),
    h("p", null, "Nothing here yet. Paste a link to get started."),
    h("a", { class: "btn primary", href: "#/" }, icon("plus"), "Add a download"),
  );
  const rescan = h("button", { class: "btn", type: "button" }, icon("refresh-cw"), "Rescan");
  let loaded = false;
  /** @type {{ configured: boolean } | null} */
  let jf = null;

  async function load() {
    try {
      const data = await api("GET", "/api/library");
      paint(data.entries || []);
    } catch (e) {
      if (!loaded) {
        clear(grid);
        toast(e instanceof Error ? e.message : "Couldn't load the library.", "bad");
      }
    }
  }

  /** @param {Entry} e */
  async function del(e) {
    const r = await confirmDialog({
      title: "Delete for good?",
      body: `“${e.title}” (${bytes(e.size)}) will be removed from the disk, from qBittorrent and from Jellyfin. This can't be undone.`,
      confirm: "Delete for good",
      danger: true,
    });
    if (!r.ok) return;
    try {
      const res = await api("DELETE", `/api/library/${encodeURIComponent(e.id)}?confirm=delete`);
      toast(`Deleted “${e.title}”.`, "ok");
      for (const w of res.warnings || []) toast(w, "info");
    } catch (err) {
      toast(err instanceof Error ? err.message : "Couldn't delete it.", "bad");
    }
    await Promise.all([load(), refreshState()]);
  }

  /** @param {Entry} e */
  function tile(e) {
    const playable = e.videos.some((v) => v.playable);
    const poster = h("div", { class: "poster" });
    if (e.poster) poster.append(h("img", { src: e.poster, alt: "", loading: "lazy", decoding: "async", width: 200, height: 300 }));
    else poster.append(h("span", { class: "initial", "aria-hidden": "true" }, initial(e.title)));
    if (e.scan?.state === "infected") poster.append(h("span", { class: "pill tag", "data-status": "error" }, icon("shield-alert"), "Virus found"));
    else if (jf?.configured && !e.inJellyfin)
      poster.append(h("span", { class: "pill tag", "data-status": "metadata" }, icon("loader-circle"), "Jellyfin is scanning"));
    const body = h(
      "div",
      { class: "tile-body" },
      h("div", { class: "tile-title", title: e.title }, e.title),
      h("div", { class: "tile-meta" }, `${e.category} · ${bytes(e.size)} · ${ago(e.added)}`),
    );
    if (e.quality?.badges.length)
      body.append(h("ul", { class: "badges", "aria-label": "Quality" }, ...e.quality.badges.map((b) => h("li", { class: "pill" }, b))));
    for (const n of e.quality?.notes ?? [])
      body.append(h("p", { class: "qnote", "data-level": n.level }, icon(n.level === "ok" ? "check" : n.level === "warn" ? "triangle-alert" : "info"), n.text));
    const sn = scanNote(e.scan);
    if (sn) body.append(h("p", { class: "qnote", "data-level": sn.level }, icon(sn.icon), sn.text));
    if (e.flagged.length)
      body.append(
        h(
          "span",
          { class: "flag", title: e.flagged.join(", ") },
          icon("file-warning"),
          `${e.flagged.length} risky file${e.flagged.length > 1 ? "s" : ""} (never run)`,
        ),
      );
    const actions = h("div", { class: "tile-actions" });
    if (e.jellyfinUrl)
      actions.append(h("a", { class: "btn small primary", href: e.jellyfinUrl, target: "_blank", rel: "noopener" }, icon("tv"), "Watch on TV"));
    if (playable) actions.append(h("button", { class: "btn small", type: "button", onclick: () => previewDialog(e) }, icon("circle-play"), "Preview"));
    actions.append(
      h("span", { class: "spacer" }),
      h(
        "button",
        { class: "icon-btn danger", type: "button", "aria-label": `Delete for good: ${e.title}`, title: "Delete for good", onclick: () => del(e) },
        icon("trash-2"),
      ),
    );
    return h("li", { class: "tile" }, poster, body, actions);
  }

  /** @param {Entry[]} entries */
  function paint(entries) {
    loaded = true;
    clear(grid);
    for (const e of entries) grid.append(tile(e));
    empty.hidden = entries.length > 0;
    grid.hidden = entries.length === 0;
    setText(count, entries.length ? `${entries.length} item${entries.length === 1 ? "" : "s"} · ${bytes(entries.reduce((a, e) => a + e.size, 0))}` : "");
  }

  rescan.addEventListener("click", async () => {
    try {
      await api("POST", "/api/jellyfin/refresh");
      toast("Jellyfin is rescanning.", "ok");
    } catch (e) {
      toast(e instanceof Error ? e.message : "Couldn't reach Jellyfin.", "bad");
    }
    await load();
  });

  for (let i = 0; i < 6; i++) grid.append(h("li", { class: "skeleton", "aria-hidden": "true" }));
  const el = h("div", { class: "view-library" }, h("div", { class: "page-head" }, h("div", null, h("h1", null, "Library"), count), rescan), grid, empty);
  return {
    el,
    load,
    /** @param {{ configured: boolean }} j */
    setJellyfin(j) {
      jf = j;
      rescan.hidden = !j.configured;
    },
  };
}

/**
 * What to say about a download's virus scan.
 * @param {Scan | undefined} s
 * @returns {{ level: string, icon: string, text: string } | null}
 */
function scanNote(s) {
  if (!s) return null;
  switch (s.state) {
    case "queued":
      return { level: "info", icon: "clock", text: "Waiting for the virus scan." };
    case "scanning":
      return { level: "info", icon: "loader-circle", text: "Scanning for viruses…" };
    case "offline":
      return { level: "warn", icon: "shield-alert", text: "Waiting for the virus scanner, which isn't running." };
    case "clean":
      return {
        level: "ok",
        icon: "shield-check",
        text: s.scanned
          ? `No viruses found (${s.scanned} file${s.scanned === 1 ? "" : "s"} checked${s.skipped ? ", videos skipped" : ""}).`
          : "No viruses found (only video files).",
      };
    case "infected": {
      const files = (s.threats ?? []).map((t) => `${t.file} (${t.signature})`).join(", ");
      return {
        level: "bad",
        icon: "shield-alert",
        text: `Virus found and moved to quarantine: ${files}.${s.error ? ` ${s.error}` : " Delete this download if you don't trust it."}`,
      };
    }
    case "error":
      return { level: "warn", icon: "shield-alert", text: `Virus scan failed: ${s.error || "unknown error"}` };
  }
  return null;
}
