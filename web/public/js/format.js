// @ts-check

/** @param {number} n bytes */
export function bytes(n) {
  if (!Number.isFinite(n) || n <= 0) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
  const v = n / 1024 ** i;
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
}

/** @param {number} n bytes per second */
export function speed(n) {
  return n > 0 ? `${bytes(n)}/s` : "0 B/s";
}

/** @param {number} s seconds, -1 when unknown */
export function eta(s) {
  if (s == null || s < 0) return "—";
  if (s < 60) return `${Math.max(1, Math.round(s))}s`;
  if (s < 3600) return `${Math.round(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ${Math.round((s % 3600) / 60)}m`;
  return `${Math.floor(s / 86400)}d ${Math.round((s % 86400) / 3600)}h`;
}

/** @param {string | Date | undefined} since */
export function uptime(since) {
  if (!since) return "—";
  const s = Math.max(0, (Date.now() - new Date(since).getTime()) / 1000);
  if (s < 60) return "just now";
  return eta(s);
}

const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
/** @param {string | number | Date} when */
export function ago(when) {
  const d = typeof when === "number" ? when * 1000 : new Date(when).getTime();
  const s = (d - Date.now()) / 1000;
  const steps = /** @type {[number, Intl.RelativeTimeFormatUnit][]} */ ([
    [60, "second"],
    [3600, "minute"],
    [86400, "hour"],
    [2592000, "day"],
    [31536000, "month"],
    [Infinity, "year"],
  ]);
  let div = 1;
  for (const [limit, unit] of steps) {
    if (Math.abs(s) < limit) return Math.abs(s) < 45 && unit === "second" ? "just now" : rtf.format(Math.round(s / div), unit);
    div = limit;
  }
  return "";
}

/** @param {string} s */
export function initial(s) {
  const m = s.match(/[\p{L}\p{N}]/u);
  return m ? m[0].toUpperCase() : "S";
}
