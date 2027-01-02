import type { WindowLike } from '../shared/types.js'
import { getWindowLike, trimTrailingSlash } from '../shared/utils.js'
import { getProxyInfo } from './detect.js'

type Options = { windowObject?: WindowLike; proxyGlobalNames?: string[] }

// Web Console mounts a preview below an opaque, origin-local path. Respect only
// the document's explicit mount. Never infer one from an arbitrary deep link.
const previewMount = /^\/_local\/(?:ipv6\/)?([1-9]\d{0,4})\/(?!\.{1,2}\/)[a-zA-Z0-9._~-]+\/$/
const unsafe = /[\\?#\u0000-\u001f\u007f]|%(?:2e|2f|5c)|(?:^|\/)\.{1,2}(?:\/|$)/i

/** Mount for a client router. This path is local to the document and must stay out of logs. */
export function resolveRouterBasename(
  input?: WindowLike | Options,
  proxyGlobalNames?: string[]
): string {
  try {
    const path = getProxyInfo(input, proxyGlobalNames)?.primary?.path
    if (path) {
      if (!path.startsWith('/') || path.startsWith('//') || unsafe.test(path)) return '/'
      return trimTrailingSlash(path) || '/'
    }

    const win = input && !('windowObject' in input || 'proxyGlobalNames' in input)
      ? input as WindowLike
      : getWindowLike(input as Options | undefined)
    const doc = win?.document as Document | undefined
    const bases = doc?.querySelectorAll('base[href]')
    if (!bases?.length) return '/'
    const href = bases[0]?.getAttribute('href')
    // A preview and its upstream server can both declare the same base.
    // Disagreeing declarations are ambiguous even if one looks plausible.
    if (Array.from(bases).some(base => base.getAttribute('href') !== href)) return '/'
    const { origin, pathname } = win?.location ?? {}
    if (!href || !origin || !pathname || unsafe.test(pathname)) return '/'
    const match = previewMount.exec(href)
    if (!match || Number(match[1]) > 65535) return '/'
    const base = new URL(href, origin)
    if (!['https:', 'http:'].includes(base.protocol) || base.origin !== origin) return '/'
    const mount = trimTrailingSlash(href)
    return pathname === mount || pathname.startsWith(href) ? mount : '/'
  } catch {
    return '/'
  }
}
