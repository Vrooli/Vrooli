import { Fragment, type MouseEvent } from "react";

/**
 * Web addresses inside text an app sent (a Portfolio action, a source's note):
 * full `http(s)://` links, `www.` hosts, and bare hosts on common top-level
 * domains ("vrooli.com/pricing"). Trailing sentence punctuation stays text.
 */
const ADDRESS = /\b(?:https?:\/\/[^\s<>"']+|www\.[^\s<>"']+|[a-z0-9][a-z0-9-]*(?:\.[a-z0-9-]+)*\.(?:com|org|net|io|ai|dev|app|co|me|so|gg|xyz)(?:\/[^\s<>"']*)?)/gi;
const TRAILING = /[.,;:!?)\]}'"]+$/;

export type TextPart = { text: string; href?: string };

/** Splits text into plain runs and links; pure, so it is tested without a DOM. */
export function linkParts(text: string): TextPart[] {
  const parts: TextPart[] = [];
  let last = 0;
  for (const match of text.matchAll(ADDRESS)) {
    const start = match.index ?? 0;
    // An e-mail address is not a web link: skip hosts that follow "@".
    if (start > 0 && text[start - 1] === "@") continue;
    const raw = match[0];
    const address = raw.replace(TRAILING, "");
    if (!address) continue;
    if (start > last) parts.push({ text: text.slice(last, start) });
    parts.push({ text: address, href: /^https?:\/\//i.test(address) ? address : `https://${address}` });
    last = start + address.length;
  }
  if (last < text.length) parts.push({ text: text.slice(last) });
  return parts;
}

/** A link inside a clickable row opens the address, not the row. */
const keepToLink = (e: MouseEvent) => e.stopPropagation();

/** Text with its web addresses as links that open in a new tab. */
export function LinkedText({ text }: { text: string }) {
  return (
    <>
      {linkParts(text).map((part, i) => part.href ? (
        <a key={i} className="textlink" href={part.href} target="_blank" rel="noopener noreferrer" onClick={keepToLink} onPointerDown={keepToLink}>{part.text}</a>
      ) : <Fragment key={i}>{part.text}</Fragment>)}
    </>
  );
}
