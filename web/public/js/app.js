// @ts-check

import { ApiError, api, setCsrf } from "./api.js";
import { createAddCard, createDiskCard, createDownloads, createTvCard, createVpnCard } from "./cards.js";
import { clear, h, icon, setIcon, setText } from "./dom.js";
import { createLibrary } from "./library.js";
import { mountToasts } from "./ui.js";

const root = /** @type {HTMLElement} */ (document.getElementById("app"));
/** One controller owns every listener and timer of a signed-in session. */
let session = new AbortController();
/** @type {number[]} */
let timers = [];

async function boot() {
  try {
    const s = await fetch("/api/session", { credentials: "same-origin" }).then((r) => r.json());
    if (s.authenticated) {
      setCsrf(s.csrf);
      return startApp();
    }
  } catch {
    /* fall through to login */
  }
  showLogin();
}

// ------------------------------------------------------------ Login

function showLogin(/** @type {string} */ note = "") {
  session.abort();
  timers.forEach(clearInterval);
  timers = [];
  clear(root);
  document.title = "Sign in · Slynk";
  const pw = /** @type {HTMLInputElement} */ (
    h("input", { class: "field", id: "pw", type: "password", autocomplete: "current-password", required: true, "aria-describedby": "login-msg" })
  );
  const msg = h("p", { id: "login-msg", class: "form-msg bad", role: "alert" }, note);
  const btn = /** @type {HTMLButtonElement} */ (h("button", { class: "btn primary", type: "submit" }, "Sign in"));
  const form = h("form", { novalidate: true }, h("div", null, h("label", { class: "lbl", for: "pw" }, "Password"), pw), msg, btn);
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!pw.value) {
      msg.textContent = "Enter your password.";
      pw.focus();
      return;
    }
    btn.disabled = true;
    msg.textContent = "";
    try {
      const r = await api("POST", "/api/login", { password: pw.value });
      setCsrf(r.csrf);
      startApp();
    } catch (err) {
      msg.textContent = err instanceof ApiError ? err.message : "Couldn't sign in.";
      btn.disabled = false;
      pw.select();
    }
  });
  root.append(
    h(
      "main",
      { class: "login" },
      h(
        "div",
        { class: "card login-card" },
        h("img", { class: "logo", src: "/img/icon.svg", alt: "" }),
        h("div", null, h("h1", null, "Slynk"), h("p", { class: "tagline" }, "Grab it. Stream it. Stay private.")),
        form,
        h("p", { class: "legal-note" }, "Use Slynk only for content you have the right to download. You are responsible for what you download and share."),
      ),
    ),
  );
  pw.focus();
}

// ------------------------------------------------------------ App shell

async function startApp() {
  session = new AbortController();
  const { signal } = session;
  clear(root);
  document.title = "Slynk";

  const refresh = async () => {
    try {
      const state = await api("GET", "/api/state");
      offline.hidden = true;
      render(state);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return;
      offline.hidden = false;
    }
  };

  // --- cards
  const vpn = createVpnCard(refresh);
  const downloads = createDownloads(refresh);
  const disk = createDiskCard();
  const tv = createTvCard(refresh);
  /** @type {ReturnType<typeof createAddCard> | null} */
  let add = null;
  const library = createLibrary(refresh);

  // --- chrome
  const shieldText = h("span", null, "Checking…");
  const shield = h("div", { class: "shield", role: "status", "aria-live": "polite", "data-state": "loading" }, icon("shield-check"), shieldText);
  const themeBtn = h("button", { class: "icon-btn", type: "button", "aria-label": "Switch between dark and light theme", title: "Theme" });
  const setThemeIcon = () => {
    const light =
      document.documentElement.getAttribute("data-theme") === "light" ||
      (!document.documentElement.hasAttribute("data-theme") && matchMedia("(prefers-color-scheme: light)").matches);
    themeBtn.replaceChildren(icon(light ? "moon" : "sun"));
  };
  themeBtn.addEventListener("click", () => {
    const light =
      document.documentElement.getAttribute("data-theme") === "light" ||
      (!document.documentElement.hasAttribute("data-theme") && matchMedia("(prefers-color-scheme: light)").matches);
    const next = light ? "dark" : "light";
    document.documentElement.setAttribute("data-theme", next);
    try {
      localStorage.setItem("slynk-theme", next);
    } catch {
      /* ignore */
    }
    setThemeIcon();
  });
  setThemeIcon();
  const out = h(
    "button",
    {
      class: "icon-btn",
      type: "button",
      "aria-label": "Sign out",
      title: "Sign out",
      onclick: async () => {
        try {
          await api("POST", "/api/logout");
        } catch {
          /* already out */
        }
        showLogin();
      },
    },
    icon("log-out"),
  );
  const navHome = h("a", { href: "#/" }, icon("house"), "Home");
  const navLib = h("a", { href: "#/library" }, icon("library-big"), "Library");
  const tabHome = h("a", { href: "#/" }, icon("house"), "Home");
  const tabLib = h("a", { href: "#/library" }, icon("library-big"), "Library");
  const topbar = h(
    "header",
    { class: "topbar" },
    h("a", { class: "brand", href: "#/", "aria-label": "Slynk home" }, h("img", { src: "/img/icon.svg", alt: "" }), h("span", null, "slynk")),
    h("nav", { class: "nav", "aria-label": "Main" }, navHome, navLib),
    h("div", { class: "spacer" }),
    shield,
    themeBtn,
    out,
  );
  const banners = h("div", { class: "banners" });
  const offline = h(
    "div",
    { class: "banner bad", role: "alert", hidden: true },
    icon("circle-alert"),
    h("span", null, "Can't reach Slynk right now. Retrying…"),
  );
  const homeView = h("div", { class: "home", id: "view-home" });
  const toasts = h("div", { class: "toasts", role: "status", "aria-live": "polite" });
  mountToasts(toasts);
  const main = h("main", { id: "main", tabindex: "-1" }, offline, banners, homeView, library.el);
  root.append(
    h("a", { class: "skip", href: "#main" }, "Skip to content"),
    topbar,
    main,
    h("nav", { class: "tabbar", "aria-label": "Main" }, tabHome, tabLib),
    toasts,
  );

  // --- routing
  function route() {
    const lib = location.hash.startsWith("#/library");
    homeView.hidden = lib;
    library.el.hidden = !lib;
    for (const a of [navHome, tabHome]) lib ? a.removeAttribute("aria-current") : a.setAttribute("aria-current", "page");
    for (const a of [navLib, tabLib]) lib ? a.setAttribute("aria-current", "page") : a.removeAttribute("aria-current");
    document.title = `${lib ? "Library" : "Home"} · Slynk`;
    if (lib) library.load();
  }
  addEventListener("hashchange", route, { signal });
  addEventListener("slynk:signed-out", () => showLogin("You were signed out. Sign in again to continue."), { once: true, signal });

  // --- render
  function render(/** @type {any} */ s) {
    if (!add) {
      add = createAddCard(s.categories, refresh);
      homeView.append(vpn.el, add.el, downloads.el, tv.el, disk.el);
      route();
    }
    vpn.update(s.vpn);
    add.setVpn(s.vpn.state === "connected");
    downloads.update(s.torrents, s.dlSpeed, s.upSpeed);
    disk.update(s.disk);
    tv.update(s.jellyfin);
    library.setJellyfin(s.jellyfin);

    // header shield
    const st = s.vpn.state;
    shield.dataset.state = st;
    setIcon(shield, st === "connected" ? "shield-check" : st === "off" ? "shield-off" : st === "error" ? "shield-alert" : "loader-circle");
    setText(
      shieldText,
      st === "connected"
        ? "Protected"
        : st === "off"
          ? "Not protected"
          : st === "error"
            ? "VPN unavailable"
            : st === "disconnecting"
              ? "Switching off…"
              : "Connecting…",
    );
    document.title = `${s.dlSpeed > 0 ? "↓ " : ""}${location.hash.startsWith("#/library") ? "Library" : "Home"} · Slynk`;

    // banners for things the user can act on
    clear(banners);
    const b = (/** @type {string} */ kind, /** @type {string} */ ic, /** @type {string} */ text) =>
      banners.append(h("div", { class: `banner ${kind}` }, icon(ic), h("span", null, text)));
    if (!s.qbittorrent.ok) b("bad", "circle-alert", s.qbittorrent.error || "Can't reach qBittorrent.");
    if (s.disk.level === "critical") b("bad", "triangle-alert", "The disk is almost full, so new downloads are blocked. Delete something from the library.");
    if (s.vpn.state === "error" && s.vpn.error) b("bad", "shield-alert", s.vpn.error);
  }

  await refresh();
  timers.push(
    window.setInterval(() => {
      if (!document.hidden) refresh();
    }, 2000),
    window.setInterval(() => {
      if (!document.hidden && location.hash.startsWith("#/library") && !document.querySelector("dialog[open]")) library.load();
    }, 12000),
  );
  document.addEventListener(
    "visibilitychange",
    () => {
      if (!document.hidden) refresh();
    },
    { signal },
  );
}

boot();
