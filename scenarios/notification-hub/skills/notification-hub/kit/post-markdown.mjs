// This parser runs in the sealed post preview and in the Hub's URL allowlist.
export function postWebURL(value) {
  if (!/^https?:\/\/[^/\s\\?#]+/i.test(value) || /[\s\\]/.test(value)
      || /^https?:\/\/[^/?#]*@/i.test(value)) return null;
  try {
    const url = new URL(value);
    return url.hostname && !url.username && !url.password && url.href.length <= 12_000 ? url.href : null;
  } catch (_) {
    return null;
  }
}

export function postInlineParts(source) {
  const markers = /\\([\\*\x60[\]!])|\x60([^\x60\n]+)\x60|\*\*([^*\n]+)\*\*|\*([^*\n]+)\*|(!?)\[([^[\]\n]+)\]\(((?:[^()\s<>]|\([^()\s<>]*\))+)\)/g;
  const parts = [];
  let match, end = 0;
  while ((match = markers.exec(source))) {
    if (match.index > end) parts.push({ kind: "text", text: source.slice(end, match.index) });
    if (match[1]) parts.push({ kind: "text", text: match[1] });
    else if (match[2]) parts.push({ kind: "code", text: match[2] });
    else if (match[3]) parts.push({ kind: "strong", text: match[3] });
    else if (match[4]) parts.push({ kind: "em", text: match[4] });
    else {
      const url = !match[5] && postWebURL(match[7]);
      parts.push(url ? { kind: "link", text: match[6], url } : { kind: "text", text: match[0] });
    }
    end = markers.lastIndex;
  }
  if (end < source.length) parts.push({ kind: "text", text: source.slice(end) });
  return parts;
}

export function postFenceMarker(line) {
  return line.match(/^(\x60{3,}|~{3,})(.*)$/);
}

export function closesPostFence(marker, opening) {
  return Boolean(marker && marker[1][0] === opening[0] && marker[1].length >= opening.length && !marker[2].trim());
}

export function postMarkdownURLs(source) {
  const urls = new Set();
  let opening = null;
  for (const line of source.replace(/\r\n?/g, "\n").split("\n")) {
    const marker = postFenceMarker(line);
    if (opening) {
      if (closesPostFence(marker, opening)) opening = null;
    } else if (marker) {
      opening = marker[1];
    } else {
      for (const part of postInlineParts(line)) if (part.kind === "link") urls.add(part.url);
    }
  }
  return urls;
}
