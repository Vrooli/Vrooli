export const esc = (value) =>
  String(value ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
export async function api(path, { body, method = "GET", ...options } = {}) {
  const response = await fetch(path.replace(/^\/api\//, "./api/"), {
    method,
    cache: "no-store",
    ...options,
    ...(body === undefined
      ? {}
      : {
          body: JSON.stringify(body),
          headers: { "Content-Type": "application/json" },
        }),
  });
  const text = await response.text();
  let result;
  try {
    result = text ? JSON.parse(text) : null;
  } catch {
    throw new Error(
      response.ok
        ? "Expected an API response. Check the connection."
        : text.slice(0, 250),
    );
  }
  if (!response.ok)
    throw Object.assign(
      new Error(result?.error || result?.message || response.statusText),
      { status: response.status },
    );
  return result;
}
export function recordStore(project, records, request = api) {
  const find = (kind, key) =>
    records.find((r) => r.kind === kind && r.key === key);
  async function change(kind, key, data, method) {
    const prior = find(kind, key);
    const record = await request(
      "/api/v1/projects/" +
        project.id +
        "/records/" +
        encodeURIComponent(kind) +
        "/" +
        encodeURIComponent(key),
      { method, body: { revision: prior?.revision ?? 0, data } },
    );
    if (prior) records.splice(records.indexOf(prior), 1);
    if (method === "PUT") records.push(record);
    return record;
  }
  return {
    records,
    get: (kind, key) => find(kind, key)?.data,
    list: (kind) => records.filter((r) => r.kind === kind),
    save: (kind, key, data) => change(kind, key, data, "PUT"),
    remove: (kind, key) => change(kind, key, undefined, "DELETE"),
  };
}
export function pageURL(raw) {
  const value = raw.trim();
  let url;
  try {
    url = new URL(value.includes("://") ? value : "https://" + value);
  } catch {
    throw Error("Enter a website address, for example example.com/product.");
  }
  const privateField =
    /token|secret|password|passwd|credential|authorization|auth|session|cookie|key|signature|assertion|ticket|^sig$|^jwt$|^bearer$|^code$/i;
  if (
    [
      ...url.searchParams.keys(),
      ...new URLSearchParams(url.hash.slice(1)).keys(),
    ].some((key) => privateField.test(key))
  ) {
    throw Error(
      "Remove sign-in details and secret parameters before saving this address.",
    );
  }
  if (
    !["http:", "https:"].includes(url.protocol) ||
    url.username ||
    url.password
  )
    throw new Error(
      "Enter a public HTTP or HTTPS address without credentials.",
    );
  return url.href;
}

// Storage can be unavailable inside an embedded or private browser. It is
// optional for editing, and project membership is always checked by the API.
export function browserStore(getStore) {
  const fallback = new Map();
  return {
    read(key) {
      try {
        return getStore().getItem(key) ?? fallback.get(key);
      } catch {
        return fallback.get(key);
      }
    },
    write(key, value) {
      if (value == null) fallback.delete(key);
      else fallback.set(key, value);
      try {
        if (value == null) getStore().removeItem(key);
        else getStore().setItem(key, value);
      } catch {
        // Continue with this page's memory only.
      }
    },
  };
}
