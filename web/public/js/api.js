// @ts-check

let csrf = "";
/** @param {string} t */
export function setCsrf(t) {
  csrf = t;
}

export class ApiError extends Error {
  /** @param {string} message @param {number} status */
  constructor(message, status) {
    super(message);
    this.status = status;
  }
}

/**
 * Call the Slynk API. JSON bodies are sent as JSON; FormData is sent as is.
 * @param {string} method
 * @param {string} path
 * @param {any} [body]
 * @returns {Promise<any>}
 */
export async function api(method, path, body) {
  /** @type {RequestInit} */
  const init = { method, headers: {}, credentials: "same-origin" };
  const headers = /** @type {Record<string, string>} */ (init.headers);
  if (method !== "GET") headers["X-CSRF-Token"] = csrf;
  if (body instanceof FormData) init.body = body;
  else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch(path, init);
  } catch {
    throw new ApiError("Can't reach Slynk. Check your connection.", 0);
  }
  /** @type {any} */
  let data = null;
  try {
    data = await res.json();
  } catch {
    /* empty body */
  }
  if (res.status === 401 && path !== "/api/login") window.dispatchEvent(new Event("slynk:signed-out"));
  if (!res.ok) throw new ApiError(data?.error || `Something went wrong (${res.status}).`, res.status);
  return data;
}
