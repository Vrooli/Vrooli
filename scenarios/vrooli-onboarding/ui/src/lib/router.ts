import { readWayBack, type WayBack, wayBackHere, wayBackQuery } from "@vrooli/api-base/client/way-back";
import { useSyncExternalStore } from "react";
import { LOCAL } from "../api/answer";
import { isRecord } from "./values";

/** Real addresses without a routing library: one path, one search, one state per step in the history. */
export interface Here {
  path: string;
  target: string;
  /** Where whoever sent the person here wants them back. */
  way?: WayBack;
  /** What somebody who may not say yes asks a person to look at, as it came. Not checked yet. */
  wishes?: string;
  /** A short-lived local handle for a plan already planned on the server. It carries no private source. */
  review?: string;
  /** The path that led here, when it was one of ours. */
  from?: string;
  /** What the step before handed over. It survives a reload. */
  data?: unknown;
}

interface Entry {
  from?: string;
  data?: unknown;
}

const listeners = new Set<() => void>();
const scrolls = new Map<string, number>();
let arrival: "first" | "forward" | "back" = "first";
let focusOwed = false;

/** The part of the address that belongs to whoever serves us, for example a proxy path. */
function mount(): string {
  const base = document.querySelector("base")?.getAttribute("href");
  return base ? new URL(base, window.location.href).pathname.replace(/\/$/, "") : "";
}

function read(): Here {
  const root = mount();
  const full = window.location.pathname;
  const path = (root && full.startsWith(root) ? full.slice(root.length) : full).replace(/\/+$/, "") || "/";
  const state: unknown = window.history.state;
  const entry = isRecord(state) ? state : {};
  const from = typeof entry.from === "string" && isPlace(entry.from) ? entry.from : undefined;
  const data = entry.data;
  const asked = new URLSearchParams(window.location.search);
  return { path, target: asked.get("target") || LOCAL, way: readWayBack(window.location.search), wishes: asked.get("wishes") ?? undefined, review: asked.get("review") ?? undefined, from, data };
}

let here: Here | undefined;
const current = (): Here => (here ??= read());

function moved(how: "forward" | "back", quiet = false): void {
  here = read();
  arrival = how;
  focusOwed = !quiet;
  listeners.forEach((tell) => { tell(); });
}

const onPop = (): void => { moved("back"); };

function subscribe(tell: () => void): () => void {
  if (!listeners.size) {
    here = read();
    window.addEventListener("popstate", onPop);
  }
  listeners.add(tell);
  return () => {
    listeners.delete(tell);
    if (!listeners.size) {
      window.removeEventListener("popstate", onPop);
      here = undefined;
    }
  };
}

export const useHere = (): Here => useSyncExternalStore(subscribe, current);

/** The address of a place, on the computer we are on unless another is named. */
export function addressOf(path: string, target = current().target): string {
  return `${mount()}${path}${target === LOCAL ? "" : `?target=${encodeURIComponent(target)}`}`;
}

/** A path of ours, as the server names a place: "/keys". Never the address of another host. */
export const isPlace = (href: string): boolean => /^\/(?!\/)/.test(href);

/** An address that leads to a place of ours, and to nothing else. */
export function isOurs(address: string): boolean {
  try {
    const { origin, pathname } = new URL(address);
    return origin === window.location.origin && pathname.startsWith(`${mount()}/`);
  } catch {
    return false;
  }
}

/** Where a helper is made ready: its maker's page in a new window, or a page of ours that leads back here. */
export function mending(url: string): { href: string; elsewhere: boolean } | undefined {
  if (/^https?:\/\//.test(url)) return { href: url, elsewhere: true };
  if (!wayBackHere(url)) return undefined;
  const address = addressOf(url);
  return { href: `${address}${address.includes("?") ? "&" : "?"}${wayBackQuery(`${window.location.pathname}${window.location.search}`)}`, elsewhere: false };
}

interface GoOptions {
  target?: string;
  replace?: boolean;
  data?: unknown;
  /** The same screen with another part of it open: the focus and the list stay where they are. */
  quiet?: boolean;
}

export function go(path: string, { target, replace, data, quiet }: GoOptions = {}): void {
  const address = addressOf(path, target);
  const entry: Entry = { from: replace ? current().from : current().path, data };
  if (replace) window.history.replaceState(entry, "", address);
  else window.history.pushState(entry, "", address);
  moved("forward", quiet);
}

/** Back to a place above this one. When we came from there, the list still stands where it stood. */
export function goUp(path: string): void {
  if (current().from === path) window.history.back();
  else go(path);
}

/** Home, or a message that was read there. */
export const isFromHome = (from?: string): boolean => from === "/" || (from?.startsWith("/needs/") ?? false);

export const goBack = (): void => { window.history.back(); };

/** Match "/app/:id" against a path. Answers with the named pieces, or nothing. ":id+" takes one piece or more, with their slashes. */
export function match(pattern: string, path: string): Record<string, string> | undefined {
  const want = pattern.split("/");
  const have = path.split("/");
  const long = want.findIndex((piece) => piece.endsWith("+"));
  if (long >= 0 && have.length >= want.length) {
    want[long] = want[long]?.slice(0, -1) ?? "";
    have.splice(long, have.length - want.length + 1, have.slice(long, long + have.length - want.length + 1).join("/"));
  }
  if (want.length !== have.length) return undefined;
  const found: Record<string, string> = {};
  for (const [i, piece] of want.entries()) {
    const value = have[i] ?? "";
    if (piece.startsWith(":")) {
      if (!value) return undefined;
      try {
        found[piece.slice(1)] = value.split("/").map(decodeURIComponent).join("/");
      } catch {
        return undefined;
      }
    } else if (piece !== value) return undefined;
  }
  return found;
}

/** True once after each move, for the title that takes the focus. */
export function takeFocus(): boolean {
  const owed = focusOwed;
  focusOwed = false;
  return owed;
}

/** Going back returns to where the list stood. Going forward starts at the top. */
export const keepScroll = (path: string, top: number): void => { scrolls.set(path, top); };
export const scrollFor = (path: string): number => (arrival === "back" ? scrolls.get(path) ?? 0 : 0);

export const isAddress = (href: string): boolean => /^(https?:\/\/|\/)/.test(href);

/** An ordinary link. What is not ours opens beside this page. */
export const leaving = ({ href, elsewhere }: { href: string; elsewhere: boolean }): React.ComponentProps<"a"> => (elsewhere ? { href, target: "_blank", rel: "noreferrer" } : { href });
