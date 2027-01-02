// Parse locally. A correctly shaped link is not evidence of publication or ownership.
function address(value) {
  if (typeof value !== "string" || !/^https:\/\/[^/]/i.test(value.trim()) || /[\\\s]/.test(value.trim()))
    return null;
  try {
    const url = new URL(value.trim());
    if (
      url.protocol !== "https:" ||
      url.username ||
      url.password ||
      !url.hostname.includes(".") ||
      !url.hostname.split(".").every((part) => /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(part))
    )
      return null;
    return url;
  } catch {
    return null;
  }
}

export function cleanDestination(value) {
  const raw = value.trim();
  return address(raw.includes("://") ? raw : "https://" + raw)?.href || "";
}

export function profileLink(platform, handle) {
  const name = encodeURIComponent(handle.replace(/^@/, ""));
  return (
    {
      Instagram: "https://www.instagram.com/" + name + "/",
      X: "https://x.com/" + name,
      YouTube: "https://www.youtube.com/@" + name,
    }[platform] || ""
  );
}

function videoID(url) {
  if (url.hostname === "youtu.be") return url.pathname.match(/^\/([\w-]+)\/?$/)?.[1];
  if (!["youtube.com", "www.youtube.com", "m.youtube.com"].includes(url.hostname)) return "";
  if (url.pathname === "/watch") return url.searchParams.get("v")?.match(/^[\w-]+$/)?.[0];
  return url.pathname.match(/^\/(?:shorts|live)\/([\w-]+)\/?$/)?.[1];
}

export function isPermalink(value, account) {
  const url = address(value);
  if (!url) return false;
  const path = url.pathname;
  const host = url.hostname.replace(/^www\./, "");
  if (account.p === "Website") return url.origin === address(account.url)?.origin && path.length > 1;
  if (url.port) return false;
  switch (account.p) {
    case "YouTube":
      return Boolean(videoID(url));
    case "Instagram":
      return host === "instagram.com" && /^\/(p|reel|tv)\/[\w-]+\/?$/.test(path);
    case "X":
      return (
        host === "x.com" &&
        /^\/\w+\/status\/\d+\/?$/.test(path) &&
        path.split("/")[1].toLowerCase() === account.h.replace(/^@/, "").toLowerCase()
      );
    case "LinkedIn":
      return host === "linkedin.com" && /^\/(posts|feed\/update|pulse)\/[^/]+\/?$/.test(path);
    default:
      return false;
  }
}

export function receiptKey(value) {
  const url = address(value);
  if (!url) return value.trim();
  const video = videoID(url);
  if (video) return "youtube.com/watch?v=" + video;
  const host = url.host.replace(/^www\./, "");
  let path = url.pathname.replace(/\/$/, "");
  if (host === "x.com" && /^\/\w+\/status\/\d+$/.test(path)) path = "/" + path.split("/").at(-1);
  if (host === "instagram.com" && /^\/(p|reel|tv)\/[\w-]+$/.test(path)) path = "/" + path.split("/").at(-1);
  return host + path;
}

// A public comment shares a parent path on several platforms. Keep the
// provider's comment ID and remove unrelated tracking from the dedupe key.
export function commentKey(raw, account, parent, outgoing = false) {
  const u = address(raw);
  if (!u || u.hash || !isPermalink(parent, account)) return "";
  for (const k of u.searchParams.keys()) {
    if (u.searchParams.getAll(k).length !== 1) return "";
    if (!["v", "lc", "commentUrn", "comment_id", "s", "t", "si", "feature", "trk"].includes(k) && !k.startsWith("utm_")) return "";
  }
  const original = receiptKey(parent);
  if (account.p === "X") {
    if (!isPermalink(raw, outgoing ? account : {...account, h: u.pathname.split("/")[1]})) return "";
    const key = receiptKey(raw);
    return key === original ? "" : key;
  }
  const field = {YouTube:"lc", LinkedIn:"commentUrn", Instagram:"comment_id", Website:"comment_id"}[account.p];
  const id = field && u.searchParams.get(field);
  if (!id || !/^[A-Za-z0-9._:@(),-]{1,256}$/.test(id) || receiptKey(raw) !== original) return "";
  return original.replace("youtube.com/watch?v=", "youtube.com/") + "#comment/" + id;
}
