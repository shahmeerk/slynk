// @ts-check

import { ApiError, api } from "./api.js";
import { clear, h, icon, setIcon, setText } from "./dom.js";
import { bytes, eta, speed, uptime } from "./format.js";
import { confirmDialog, toast } from "./ui.js";

/** @typedef {{ state: string, protected: boolean, desired: string, ip?: string, country?: string, region?: string, city?: string, provider?: string, since?: string, error?: string }} Vpn */
/** @typedef {{ hash: string, name: string, category: string, status: string, progress: number, size: number, downloaded: number, uploaded: number, dlSpeed: number, upSpeed: number, eta: number, peers: number, added: number, paused: boolean, done: boolean }} Torrent */

const STATUS_TEXT = /** @type {Record<string, string>} */ ({
  downloading: "Downloading",
  metadata: "Getting info",
  stalled: "Waiting for peers",
  queued: "Queued",
  paused: "Paused",
  done: "Done",
  seeding: "Done",
  checking: "Checking",
  error: "Problem",
});

// ---------------------------------------------------------------- VPN

export function createVpnCard(/** @type {() => Promise<void>} */ refresh) {
  const knob = h("span", { class: "knob" });
  const sw = h(
    "button",
    { class: "switch", type: "button", role: "switch", "aria-checked": "false", "aria-labelledby": "vpn-label", "aria-describedby": "vpn-sub" },
    knob,
  );
  const label = h("div", { class: "vpn-label", id: "vpn-label" }, "Checking…");
  const sub = h("p", { class: "vpn-sub", id: "vpn-sub", "aria-live": "polite" });
  const dIp = h("dd", { class: "mono" }),
    dLoc = h("dd"),
    dProv = h("dd"),
    dUp = h("dd");
  const facts = h(
    "dl",
    { class: "facts" },
    h("dt", null, icon("globe"), "Public IP"),
    dIp,
    h("dt", null, icon("server"), "Exit"),
    dLoc,
    h("dt", null, icon("shield-check"), "Provider"),
    dProv,
    h("dt", null, icon("clock"), "Connected for"),
    dUp,
  );
  const err = h("div", { class: "alert-inline", role: "alert", hidden: true });
  let busy = false;
  /** @type {Vpn | null} */
  let last = null;

  sw.addEventListener("click", async () => {
    if (busy || !last || ["connecting", "disconnecting"].includes(last.state)) return;
    const turnOn = last.state !== "connected";
    busy = true;
    try {
      await api("POST", "/api/vpn", { on: turnOn });
      toast(turnOn ? "Connecting the VPN…" : "Pausing torrents and switching the VPN off…", "info");
    } catch (e) {
      toast(e instanceof Error ? e.message : "Couldn't switch the VPN.", "bad");
    }
    busy = false;
    await refresh();
  });

  const copy = {
    connected: ["Protected", "All torrent traffic goes through the VPN."],
    off: ["Torrents paused", "The VPN is off, so nothing downloads. Switch it on to carry on."],
    connecting: ["Connecting…", "Hang on, this can take up to a minute. Downloads resume by themselves."],
    disconnecting: ["Switching off…", "Pausing your torrents first, then closing the tunnel."],
    error: ["VPN unavailable", "Slynk can't check the VPN. Nothing can leak, but nothing will download either."],
    loading: ["Checking…", ""],
  };

  const el = h(
    "section",
    { class: "card a-vpn", "aria-labelledby": "vpn-h" },
    h("div", { class: "card-head" }, h("h2", { id: "vpn-h" }, icon("shield-check"), "VPN")),
    h("div", { class: "vpn-main" }, sw, h("div", null, label, sub)),
    facts,
    err,
  );
  sw.dataset.state = label.dataset.state = "loading";
  setIcon(knob, "loader-circle");

  return {
    el,
    /** @param {Vpn} v */
    update(v) {
      last = v;
      const [t, s] = copy[/** @type {keyof typeof copy} */ (v.state)] || copy.error;
      sw.dataset.state = label.dataset.state = v.state;
      sw.setAttribute("aria-checked", String(v.state === "connected"));
      sw.setAttribute("aria-busy", String(v.state === "connecting" || v.state === "disconnecting"));
      setIcon(knob, v.state === "connected" ? "shield-check" : v.state === "off" ? "shield-off" : v.state === "error" ? "shield-alert" : "loader-circle");
      setText(label, t);
      setText(sub, s);
      const on = v.state === "connected";
      setText(dIp, on ? v.ip || "—" : "Hidden: VPN not connected");
      setText(dLoc, on ? [v.city, v.country].filter(Boolean).join(", ") || "—" : "—");
      setText(dProv, on ? v.provider || "—" : "—");
      setText(dUp, on ? uptime(v.since) : "—");
      err.hidden = !v.error;
      setText(err, v.error || "");
    },
  };
}

// ---------------------------------------------------------------- Add

export function createAddCard(/** @type {string[]} */ categories, /** @type {() => Promise<void>} */ refresh) {
  const text = /** @type {HTMLTextAreaElement} */ (
    h("textarea", {
      class: "field",
      id: "link",
      rows: 3,
      placeholder: "magnet:?xt=urn:btih:…  or  https://…/file.torrent",
      autocomplete: "off",
      spellcheck: "false",
    })
  );
  const fileInput = /** @type {HTMLInputElement} */ (
    h("input", { type: "file", accept: ".torrent,application/x-bittorrent", multiple: true, hidden: true, id: "file" })
  );
  const chips = h("div", { class: "files-picked" });
  const msg = h("p", { class: "form-msg", role: "status" });
  const submit = /** @type {HTMLButtonElement} */ (h("button", { class: "btn primary", type: "submit" }, icon("plus"), "Add link"));
  const hint = h("p", { class: "muted", style: "font-size:.875rem", hidden: true }, "Turn the VPN on to add downloads.");
  /** @type {File[]} */
  let files = [];
  let vpnUp = false;

  const saved = localStorage.getItem("slynk-category");
  const cat = categories.includes(saved || "") ? saved : categories[0];
  const seg = h(
    "div",
    { class: "seg", role: "radiogroup", "aria-label": "Category" },
    categories.map((c) => {
      const input = /** @type {HTMLInputElement} */ (h("input", { type: "radio", name: "category", value: c }));
      input.checked = c === cat;
      input.addEventListener("change", () => localStorage.setItem("slynk-category", c));
      return h("label", null, input, h("span", null, c));
    }),
  );

  function paintFiles() {
    clear(chips);
    files.forEach((f, i) => {
      chips.append(
        h(
          "span",
          { class: "chip" },
          icon("link"),
          f.name,
          h(
            "button",
            {
              type: "button",
              "aria-label": `Remove ${f.name}`,
              onclick: () => {
                files.splice(i, 1);
                paintFiles();
              },
            },
            icon("x"),
          ),
        ),
      );
    });
    setText(submit.lastChild || submit, files.length && !text.value.trim() ? (files.length > 1 ? "Add files" : "Add file") : "Add link");
  }
  /** @param {FileList | File[]} list */
  function pick(list) {
    const ok = [...list].filter((f) => f.name.toLowerCase().endsWith(".torrent"));
    if (ok.length < [...list].length) {
      msg.className = "form-msg bad";
      msg.textContent = "Only .torrent files can be added here.";
    }
    files = [...files, ...ok].slice(0, 5);
    paintFiles();
  }
  fileInput.addEventListener("change", () => {
    if (fileInput.files) pick(fileInput.files);
    fileInput.value = "";
  });
  const drop = h("div", { class: "drop" }, text);
  for (const ev of ["dragenter", "dragover"])
    drop.addEventListener(ev, (e) => {
      e.preventDefault();
      drop.classList.add("over");
    });
  for (const ev of ["dragleave", "drop"]) drop.addEventListener(ev, () => drop.classList.remove("over"));
  drop.addEventListener("drop", (e) => {
    e.preventDefault();
    const dt = /** @type {DragEvent} */ (e).dataTransfer;
    if (dt) pick(dt.files);
  });
  text.addEventListener("input", paintFiles);

  const form = h(
    "form",
    { class: "add-form", novalidate: true },
    h("div", null, h("label", { class: "lbl", for: "link" }, "Magnet link or .torrent link"), drop),
    chips,
    h(
      "div",
      { class: "add-row" },
      seg,
      h(
        "div",
        { style: "display:flex;gap:8px;flex-wrap:wrap" },
        h("button", { class: "btn", type: "button", onclick: () => fileInput.click() }, icon("upload"), "Choose .torrent file"),
        submit,
      ),
    ),
    hint,
    msg,
    fileInput,
  );

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    msg.className = "form-msg";
    msg.textContent = "";
    const url = text.value.trim();
    if (!url && !files.length) {
      msg.className = "form-msg bad";
      msg.textContent = "Paste a magnet link or choose a .torrent file first.";
      text.focus();
      return;
    }
    const category = /** @type {HTMLInputElement} */ (form.querySelector("input[name=category]:checked")).value;
    submit.disabled = true;
    try {
      if (files.length) {
        const fd = new FormData();
        fd.set("category", category);
        if (url) fd.set("url", url);
        for (const f of files) fd.append("file", f);
        await api("POST", "/api/torrents", fd);
      } else await api("POST", "/api/torrents", { url, category });
      text.value = "";
      files = [];
      paintFiles();
      toast("Added. It will show up in Downloads in a moment.", "ok");
      await refresh();
    } catch (err) {
      msg.className = "form-msg bad";
      msg.textContent = err instanceof ApiError ? err.message : "Couldn't add that. Try again.";
    }
    submit.disabled = !vpnUp;
  });

  const el = h(
    "section",
    { class: "card a-add", "aria-labelledby": "add-h" },
    h("div", { class: "card-head" }, h("h2", { id: "add-h" }, icon("link"), "Add a download")),
    form,
  );
  return {
    el,
    /** @param {boolean} up */
    setVpn(up) {
      vpnUp = up;
      submit.disabled = !up;
      hint.hidden = up;
    },
  };
}

// ---------------------------------------------------------------- Downloads

export function createDownloads(/** @type {() => Promise<void>} */ refresh) {
  const list = h("ul", { class: "list", "aria-label": "Downloads" });
  const doneList = h("ul", { class: "list", "aria-label": "Finished downloads" });
  const doneSummary = h("summary", null, "Finished");
  const doneBox = h("details", { class: "finished" }, doneSummary, doneList);
  const emptyText = h("p", null, "Nothing here yet. Paste a link to get started.");
  const empty = h("div", { class: "empty" }, icon("download", "big"), emptyText);
  const speeds = h("span", { class: "muted mono", "aria-live": "off" });
  /** @type {Map<string, any>} */
  const rows = new Map();

  function makeRow(/** @type {Torrent} */ t) {
    const name = h("div", { class: "dl-name" });
    const toggle = h("button", { class: "icon-btn", type: "button" });
    const remove = h("button", { class: "icon-btn danger", type: "button" }, icon("trash-2"));
    const fill = h("i");
    const bar = h("div", { class: "bar", role: "progressbar", "aria-valuemin": 0, "aria-valuemax": 100 }, fill);
    const pill = h("span", { class: "pill" }),
      cat = h("span", { class: "pill cat" });
    const pct = h("span", { class: "mono" }),
      size = h("span"),
      down = h("span", null, icon("arrow-down"), h("span")),
      up = h("span", { class: "dl-up" }, icon("arrow-up"), h("span")),
      etaEl = h("span", null, icon("clock"), h("span")),
      peers = h("span", null, icon("users"), h("span"));
    const li = h(
      "li",
      { class: "dl" },
      h("div", { class: "dl-top" }, name, h("div", { class: "dl-actions" }, toggle, remove)),
      bar,
      h("div", { class: "dl-meta" }, pill, cat, pct, size, down, up, etaEl, peers),
    );
    const row = { li, name, toggle, remove, fill, bar, pill, cat, pct, size, down, up, etaEl, peers, t };
    toggle.addEventListener("click", async () => {
      const cur = row.t;
      try {
        await api("POST", `/api/torrents/${cur.hash}/${cur.paused ? "resume" : "pause"}`);
      } catch (e) {
        toast(e instanceof Error ? e.message : "Couldn't do that.", "bad");
      }
      await refresh();
    });
    remove.addEventListener("click", async () => {
      const cur = row.t;
      const r = await confirmDialog({
        title: "Remove this download?",
        body: `“${cur.name}” will stop and leave the list.`,
        confirm: "Remove",
        danger: true,
        checkbox: { label: cur.done ? "Also delete the files (they're in your library)" : "Also delete what's been downloaded so far", checked: !cur.done },
      });
      if (!r.ok) return;
      try {
        await api("DELETE", `/api/torrents/${cur.hash}?files=${r.checked ? 1 : 0}`);
        toast("Removed.", "ok");
      } catch (e) {
        toast(e instanceof Error ? e.message : "Couldn't remove it.", "bad");
      }
      await refresh();
    });
    return row;
  }

  function paint(/** @type {any} */ r, /** @type {Torrent} */ t) {
    r.t = t;
    setText(r.name, t.name || "Getting info…");
    const pctNum = Math.floor(t.progress * 1000) / 10;
    r.fill.style.setProperty("--p", String(pctNum));
    r.bar.dataset.status = t.status;
    r.bar.setAttribute("aria-valuenow", String(Math.round(pctNum)));
    r.bar.setAttribute("aria-label", `${t.name} ${Math.round(pctNum)} percent`);
    setText(r.pill, STATUS_TEXT[t.status] || t.status);
    r.pill.dataset.status = t.status;
    setText(r.cat, t.category || "No category");
    r.cat.hidden = !t.category;
    setText(r.pct, `${pctNum.toFixed(1)}%`);
    setText(r.size, t.size ? `${bytes(t.downloaded)} of ${bytes(t.size)}` : "");
    const active = t.status === "downloading";
    r.down.hidden = r.etaEl.hidden = !active;
    r.peers.hidden = t.done;
    setText(r.down.lastChild, speed(t.dlSpeed));
    // Uploading: live while downloading; the total stays visible afterwards (finished torrents are stopped, so it stops growing).
    r.up.hidden = !active && !t.uploaded && !t.upSpeed;
    setText(r.up.lastChild, active || t.upSpeed ? `${speed(t.upSpeed)} · ${bytes(t.uploaded)} sent` : `${bytes(t.uploaded)} sent, now stopped`);
    r.up.title = "Uploading to other peers. BitTorrent shares pieces while downloading; Slynk stops it as soon as the download finishes.";
    setText(r.etaEl.lastChild, eta(t.eta));
    setText(r.peers.lastChild, `${t.peers} peer${t.peers === 1 ? "" : "s"}`);
    r.toggle.hidden = t.done;
    r.toggle.replaceChildren(icon(t.paused ? "play" : "pause"));
    r.toggle.setAttribute("aria-label", `${t.paused ? "Resume" : "Pause"} ${t.name}`);
    r.remove.setAttribute("aria-label", `Remove ${t.name}`);
  }

  const el = h(
    "section",
    { class: "card a-downloads", "aria-labelledby": "dl-h" },
    h("div", { class: "card-head" }, h("h2", { id: "dl-h" }, icon("download"), "Downloads"), speeds),
    list,
    empty,
    doneBox,
  );
  return {
    el,
    /** @param {Torrent[]} torrents @param {number} dl @param {number} up */
    update(torrents, dl, up) {
      const order = [...torrents].sort(
        (a, b) => Number(b.status === "downloading") - Number(a.status === "downloading") || Number(a.done) - Number(b.done) || b.added - a.added,
      );
      const seen = new Set();
      const idx = new Map([
        [list, 0],
        [doneList, 0],
      ]);
      order.forEach((t) => {
        seen.add(t.hash);
        let r = rows.get(t.hash);
        if (!r) {
          r = makeRow(t);
          rows.set(t.hash, r);
        }
        paint(r, t);
        const target = t.done ? doneList : list;
        const i = /** @type {number} */ (idx.get(target));
        if (target.children[i] !== r.li) target.insertBefore(r.li, target.children[i] || null);
        idx.set(target, i + 1);
      });
      for (const [k, r] of rows)
        if (!seen.has(k)) {
          r.li.remove();
          rows.delete(k);
        }
      const finished = order.filter((t) => t.done).length;
      doneBox.hidden = finished === 0;
      setText(doneSummary, `Finished (${finished}). Open the Library to watch or delete them`);
      const running = torrents.length - finished;
      empty.hidden = running > 0;
      setText(emptyText, torrents.length ? "Nothing downloading right now. Paste a link to add more." : "Nothing here yet. Paste a link to get started.");
      list.hidden = running === 0;
      setText(speeds, torrents.length ? `↓ ${speed(dl)}  ↑ ${speed(up)}` : "");
      speeds.title = "Total download and upload speed";
    },
  };
}

// ---------------------------------------------------------------- Storage + TV

export function createDiskCard() {
  const num = h("div", { class: "disk-num" }),
    sub = h("p", { class: "muted", style: "font-size:.875rem" });
  const fill = h("i");
  const bar = h("div", { class: "disk-bar", role: "img" }, fill);
  const note = h("div", { class: "note", hidden: true, role: "status" }, icon("triangle-alert"), h("span"));
  const el = h(
    "section",
    { class: "card disk a-disk", "aria-labelledby": "disk-h" },
    h("div", { class: "card-head" }, h("h2", { id: "disk-h" }, icon("hard-drive"), "Storage")),
    num,
    bar,
    sub,
    note,
  );
  return {
    el,
    /** @param {{ free: number, total: number, level: string, warnBytes: number, minBytes: number, autoPaused: number }} d */
    update(d) {
      el.dataset.level = d.level;
      setText(num, `${bytes(d.free)} free`);
      const used = d.total ? Math.round(((d.total - d.free) / d.total) * 100) : 0;
      fill.style.setProperty("--used", String(used));
      bar.setAttribute("aria-label", `${used} percent of the disk is used`);
      setText(sub, `of ${bytes(d.total)}`);
      note.hidden = d.level === "ok";
      note.className = `note ${d.level === "critical" ? "bad" : "warn"}`;
      setText(
        note.lastChild || note,
        d.level === "critical"
          ? `Under ${bytes(d.minBytes)} left. New downloads are blocked${d.autoPaused ? " and running ones were paused" : ""}. Delete something from the library.`
          : `Running low (under ${bytes(d.warnBytes)}). Delete things you've watched to make room.`,
      );
    },
  };
}

export function createTvCard(/** @type {() => Promise<void>} */ refresh) {
  const link = /** @type {HTMLAnchorElement} */ (h("a", { class: "btn primary", target: "_blank", rel: "noopener" }, icon("tv"), "Watch on TV"));
  const status = h("p", { class: "muted small" });
  const rescan = h("button", { class: "btn ghost small", type: "button" }, icon("refresh-cw"), "Rescan library");
  rescan.addEventListener("click", async () => {
    try {
      await api("POST", "/api/jellyfin/refresh");
      toast("Jellyfin is rescanning. New items appear in a minute.", "ok");
    } catch (e) {
      toast(e instanceof Error ? e.message : "Couldn't reach Jellyfin.", "bad");
    }
    await refresh();
  });
  const el = h(
    "section",
    { class: "card a-tv", "aria-labelledby": "tv-h" },
    h("div", { class: "card-head" }, h("h2", { id: "tv-h" }, icon("monitor-play"), "Watch on TV")),
    h("div", { class: "stack" }, h("p", { class: "muted" }, "Open Jellyfin on your TV, or right here."), link, status, rescan),
  );
  return {
    el,
    /** @param {{ ok: boolean, configured: boolean, url: string, error?: string }} j */
    update(j) {
      link.hidden = !j.url;
      if (j.url) link.href = j.url;
      rescan.hidden = !j.configured;
      setText(
        status,
        !j.url
          ? "Set SLYNK_JELLYFIN_PUBLIC_URL so this button knows where Jellyfin lives."
          : !j.ok
            ? "Jellyfin isn't answering yet. It can take a minute after a restart."
            : !j.configured
              ? "Jellyfin is running. Add its API key to Slynk to see posters and keep it in sync."
              : "Jellyfin is ready.",
      );
    },
  };
}
