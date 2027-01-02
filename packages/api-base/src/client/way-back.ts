/**
 * The way back to the app that sent a person here.
 *
 * A sender writes `?from=<app id>&back=/path`, never a whole address, so a link
 * cannot name a place outside this Vrooli. The receiver asks for that app's
 * address the way it opens apps anyway, which knows whether the person came
 * through the tunnel, and puts the path behind it. Without `from`, `back` is a
 * path on the receiver's own address.
 */
export interface WayBack {
  /** The app to return to. Absent: this address. */
  from?: string
  /** A path there, with its query. */
  path: string
}

const APP_ID = /^[a-z0-9][a-z0-9-]{0,62}$/

// A browser drops tabs and reads a backslash as a slash, so neither is read at all.
// eslint-disable-next-line no-control-regex
const isPath = (path: string): boolean => /^\/(?!\/)/.test(path) && !/[\\\u0000-\u001f\u007f]/.test(path)

/** What a page's query asks for, or nothing when it asks for something that cannot be. */
export function readWayBack(search: string): WayBack | undefined {
  const asked = new URLSearchParams(search)
  const path = asked.get('back')
  const from = asked.get('from')
  if (!path || !isPath(path) || (from !== null && !APP_ID.test(from))) return undefined
  return from === null ? { path } : { from, path }
}

/** The two parameters a sender adds to the link. */
export function wayBackQuery(path: string, from?: string): string {
  return new URLSearchParams(from ? { from, back: path } : { back: path }).toString()
}

/**
 * The link that leads back. `addressOfApp` answers with where this person can
 * open an app, or nothing when there is no such place; then there is no way back.
 */
export async function wayBackLink(
  way: WayBack,
  addressOfApp: (app: string) => Promise<string | undefined>,
  here: string = window.location.href,
): Promise<string | undefined> {
  if (!way.from) return wayBackHere(way.path, here)
  if (!isPath(way.path)) return undefined
  try {
    const address = await addressOfApp(way.from)
    if (!address) return undefined
    const base = new URL(address, here)
    if (!/^https?:$/.test(base.protocol) || base.username || base.password) return undefined
    base.search = ''
    base.hash = ''
    if (!base.pathname.endsWith('/')) base.pathname += '/'
    const link = new URL(`.${way.path}`, base)
    // Dots in the path may not climb out of where the app is mounted.
    return link.href.startsWith(base.href) ? link.href : undefined
  } catch {
    return undefined
  }
}

/** A way back without `from`: a path on this very address. */
export function wayBackHere(path: string, here: string = window.location.href): string | undefined {
  if (!isPath(path)) return undefined
  const { origin } = new URL(here)
  const link = new URL(path, origin)
  const local = `${link.pathname}${link.search}${link.hash}`
  // Dots can turn a path into one that begins with two slashes, which names a host.
  return link.origin === origin && isPath(local) ? local : undefined
}
