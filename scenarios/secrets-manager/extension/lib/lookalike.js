// The design's "Not the real site": "The address looks like one you know."
// (final/SPEC.md, toolbar button.)
//
// This module is the rule set, pure and node-testable. The background worker
// hands in the address it is about to trust and the addresses already in your
// vault; it decides whether the address only resembles one of them. A
// look-alike is refused before anything is filled, so a page code never sees a
// value meant for a different site.
//
// It is deliberately cautious: it would rather miss an exotic squat than cry
// wolf on a real, unrelated site, because a false alarm trains you to ignore
// the red bar. Two limits are honest and written down rather than hidden:
//   - It uses a two-label rule for "the site" and does not consult the public
//     suffix list, so a multi-part ending such as co.uk is only partly handled.
//   - It does not yet decode IDN (xn--) endings, so a cross-script homograph is
//     not caught until punycode decoding is added.

// Letters and digits that are commonly swapped to imitate one another, folded
// to a single representative so "g00gle" and "google" compare equal.
const CONFUSABLE_FOLD = new Map(Object.entries({
  "0": "o", "1": "l", "3": "e", "4": "a", "5": "s", "7": "t", "8": "b", "9": "g",
  "i": "l", "!": "l", "@": "a", "$": "s"
}));

export function fold(value) {
  const lowered = String(value).toLowerCase().replace(/rn/g, "m").replace(/vv/g, "w");
  let out = "";
  for (const char of lowered) out += CONFUSABLE_FOLD.get(char) || char;
  return out;
}

// The host of an address, lowercase, or "" when the address is not a readable
// http(s) address. A bare host such as "github.com" is accepted and read as
// https. Anything that is not http(s) is refused, because the toolbar only ever
// speaks about web pages.
export function hostOf(raw) {
  if (typeof raw !== "string" || !raw.trim()) return "";
  let value = raw.trim();
  if (!/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) value = `https://${value}`;
  try {
    const parsed = new URL(value);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return "";
    return parsed.hostname.toLowerCase().replace(/\.$/, "");
  } catch {
    return "";
  }
}

// The site under an address: its last two labels. Naive, and documented above.
export function registrableDomain(host) {
  const parts = String(host).toLowerCase().split(".").filter(Boolean);
  return parts.slice(-2).join(".");
}

function lastLabel(host) {
  const parts = String(host).toLowerCase().split(".").filter(Boolean);
  return parts.length ? parts[parts.length - 1] : "";
}

function nameBeforeEnding(domain) {
  const parts = String(domain).toLowerCase().split(".").filter(Boolean);
  return parts.length >= 2 ? parts.slice(0, -1).join(".") : parts[0] || "";
}

// True when every label of `inner` appears, in order and unbroken, as a run of
// labels inside `outer`. This is what catches "github.com.attacker.net": the
// labels of the site you know sit inside an address that belongs to someone
// else, while a real subdomain ("gist.github.com") belongs to the same site and
// is left alone.
function containsLabelRun(outer, inner) {
  for (let start = 0; start + inner.length <= outer.length; start++) {
    let matches = true;
    for (let offset = 0; offset < inner.length; offset++) {
      if (outer[start + offset] !== inner[offset]) { matches = false; break; }
    }
    if (matches) return true;
  }
  return false;
}

// Bounded Levenshtein: true when `left` and `right` are within `max` edits.
function withinEditDistance(left, right, max) {
  if (Math.abs(left.length - right.length) > max) return false;
  let previous = Array.from({ length: right.length + 1 }, (_, index) => index);
  for (let i = 1; i <= left.length; i++) {
    const current = [i];
    let best = i;
    for (let j = 1; j <= right.length; j++) {
      const cost = left[i - 1] === right[j - 1] ? 0 : 1;
      current[j] = Math.min(previous[j] + 1, current[j - 1] + 1, previous[j - 1] + cost);
      if (current[j] < best) best = current[j];
    }
    if (best > max) return false;
    previous = current;
  }
  return previous[right.length] <= max;
}

// The one decision: does `candidate` only resemble an address you already know?
// Returns { lookalike, resembles, reason }. `reason` is for a person reading a
// log, not for logic.
export function looksLikeKnownSite(candidate, knownAddresses = []) {
  const host = hostOf(candidate);
  if (!host) return { lookalike: false, resembles: "", reason: "unreadable" };

  const known = [];
  for (const raw of knownAddresses) {
    const knownHost = hostOf(raw);
    if (knownHost && !known.includes(knownHost)) known.push(knownHost);
  }
  // The address is one you know: it is not a copy, it is the site itself.
  if (known.includes(host)) return { lookalike: false, resembles: host, reason: "same-site" };

  const domain = registrableDomain(host);
  const name = nameBeforeEnding(domain);
  const hostLabels = host.split(".");

  for (const site of known) {
    const siteDomain = registrableDomain(site);
    // Same site (a subdomain, or the site with a different case): leave it.
    if (siteDomain === domain) continue;

    // 1. Your site's name buried inside an address that belongs to someone else.
    if (hostLabels.length > site.split(".").length && containsLabelRun(hostLabels, site.split("."))) {
      return { lookalike: true, resembles: site, reason: "buried" };
    }

    // 2. The same name with a different ending (paypal.net beside paypal.com).
    if (name && name === nameBeforeEnding(siteDomain)) {
      return { lookalike: true, resembles: site, reason: "wrong-ending" };
    }

    // 3. Look-alike letters (g00gle.com beside google.com).
    if (fold(domain) === fold(siteDomain)) {
      return { lookalike: true, resembles: site, reason: "confusable" };
    }

    // 4. One letter changed, the same ending (gooogle.com beside google.com).
    if (lastLabel(domain) === lastLabel(siteDomain) && withinEditDistance(name, nameBeforeEnding(siteDomain), 1)) {
      return { lookalike: true, resembles: site, reason: "near-miss" };
    }
  }
  return { lookalike: false, resembles: "", reason: "unrelated" };
}
