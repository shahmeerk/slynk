// Runs before first paint so the chosen theme doesn't flash. Kept tiny and dependency free.
(() => {
  try {
    const t = localStorage.getItem("slynk-theme");
    if (t === "light" || t === "dark") document.documentElement.setAttribute("data-theme", t);
  } catch (_e) {
    /* storage blocked: follow the system */
  }
})();
