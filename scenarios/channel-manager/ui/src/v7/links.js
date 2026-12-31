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
