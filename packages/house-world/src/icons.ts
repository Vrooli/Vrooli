/** An app's picture is only read from the page itself: nothing here asks another computer for anything. */
export function safeIcon(url: string | undefined): string | undefined {
  if (!url) return undefined;
  if (/^(data:image\/|blob:)/i.test(url)) return url;
  if (typeof location === 'undefined') return undefined;
  try {
    const full = new URL(url, location.href);
    return full.origin === location.origin && /^https?:$/.test(full.protocol) ? full.href : undefined;
  } catch {
    return undefined;
  }
}
