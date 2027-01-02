import { wayBackQuery } from "@vrooli/api-base/client/way-back";
import { Permission } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";

export type Level = Permission.LOOK | Permission.RENT;

/** What the address says after a person comes back from the page that takes a key. */
const PARTS = { account: "account", allow: "allow", key: "key" } as const;

const APP = "compute-manager";

interface Here { pathname: string; search: string }

/**
 * Where a key is typed. A page at this very address is opened in place of this
 * one and leads back to where the person was, with the account they were at.
 * Any other opens beside this one.
 */
export function keyPage(url: string, { providerId, level, base, here }: { providerId: string; level: Level; base: string; here: Here }): { href: string; leaves: boolean } {
  if (!/^\/(?![/\\])/.test(url)) return { href: url, leaves: false };
  const search = new URLSearchParams(here.search);
  search.set(PARTS.account, providerId);
  search.set(PARTS.allow, level === Permission.RENT ? "rent" : "look");
  const [path = "", asked = ""] = url.split("?");
  const mount = base === "/" ? "" : base;
  // The way back is a path inside this app. The other one finds out where this app is for the person.
  const inside = here.pathname.startsWith(`${mount}/`) ? here.pathname.slice(mount.length) : "/";
  const query = [asked, wayBackQuery(`${inside}?${search.toString()}`, APP)].filter(Boolean).join("&");
  return { href: `${mount}${path}?${query}`, leaves: true };
}

export interface Return { providerId: string; option: string; search: string }

/** Someone who just came back with a key, or without one, and the address without those words in it. */
export function returned(search: string): Return | undefined {
  const parts = new URLSearchParams(search);
  const providerId = parts.get(PARTS.account);
  if (!providerId) return undefined;
  // Browser Back leaves the page without an answer, and shows the account as it was.
  const option = parts.has(PARTS.key) ? `back-${parts.get(PARTS.allow) === "rent" ? "rent" : "look"}` : "";
  for (const part of Object.values(PARTS)) parts.delete(part);
  const left = parts.toString();
  return { providerId, option, search: left ? `?${left}` : "" };
}
