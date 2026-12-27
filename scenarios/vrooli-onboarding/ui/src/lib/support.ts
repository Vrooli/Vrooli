import type { WorldChoice } from "@vrooli/house-world";

/** What a page of support gets from the page before it: the look a person had in hand. */
export interface Wanted {
  world?: WorldChoice;
}

/** The browser runs on the computer that signs in, so the website can answer it directly. */
export const isBrowserHere = (host = window.location.hostname): boolean => ["localhost", "127.0.0.1", "[::1]", "::1"].includes(host);

/** Only the web. An address from an answer never runs a script. */
export const isWebAddress = (address: string): boolean => /^https?:\/\//i.test(address);

/** What a person reads of an address: where it leads. The rest is for the browser. */
export function shortOf(address: string): string {
  const { host, pathname } = new URL(address);
  return pathname.length > 1 && pathname.length < 24 ? `${host}${pathname}` : host;
}
