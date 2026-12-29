import type { OutgoingHttpHeader } from 'node:http'
import type { Request, RequestHandler, Response } from 'express'
import { canonicalOrigin } from './origin-policy.js'
import { createPortResolver, resolveExternalUrl } from './embedded.js'
import { hasFrameAncestors, headerList } from './frame-rule.js'

/** Portal opens every scenario inside its own window, from its own address. */
const HOST_SCENARIOS = ['portal']
const SCENARIO_NAME = /^[a-z0-9]+(?:-[a-z0-9]+)*$/
/** Only these reach a header: a Host value is the client's text. */
const SAFE_ORIGIN = /^https?:\/\/[a-z0-9.-]+(?::\d+)?$/i

export interface FramePolicyOptions {
  serviceName?: string
  /** Scenario names or exact origins whose pages may frame this server's pages. */
  framedBy?: readonly string[]
  /** Finds another scenario's page port. Replaced in tests. */
  resolvePort?: (scenarioName: string) => string | null
}

function defaultPortResolver(): (scenarioName: string) => string | null {
  // A desktop bundle finds its scenarios through its own runtime, a slower
  // lookup than the peer record, so its answers are kept for longer.
  if (process.env.VROOLI_DESKTOP_MODE !== 'true') {
    // A page never waits for the CLI: a scenario without a peer record is not
    // running, so it frames nothing.
    return createPortResolver(2_000, 'UI_PORT', { cliLookup: () => ({ port: null, reason: 'not-found' }) })
  }
  const resolve = createPortResolver(30_000)
  const missing = new Map<string, number>()
  return (name) => {
    if ((missing.get(name) ?? 0) > Date.now()) return null
    const port = resolve(name)
    if (!port) missing.set(name, Date.now() + 30_000)
    return port
  }
}

/** Every address a browser that reached this page may use for the framing scenario. */
function scenarioOrigins(req: Request, name: string, port: string): string[] {
  const url = new URL(resolveExternalUrl(req, name, port))
  if (!url.port) return [url.origin]
  const hosts = url.hostname === 'localhost' ? ['localhost', '127.0.0.1'] : [url.hostname]
  // Portal can serve HTTPS on the same port for devices in the network.
  return hosts.flatMap((host) => [`http://${host}:${url.port}`, `https://${host}:${url.port}`])
}

function isPage(req: Request, res: Response): boolean {
  const type = String(res.getHeader('content-type') ?? '').toLowerCase()
  if (type.includes('html')) return true
  // A 304 carries no type, and the browser keeps the stored page's headers
  // except those repeated here. An upstream's 304 keeps the upstream's rules.
  return res.statusCode === 304 && !res.hasHeader('x-vrooli-proxy-hop') &&
    String(req.headers.accept ?? '').toLowerCase().includes('text/html')
}

/**
 * Refuse to appear inside a page of another origin, so no other page can lay
 * this scenario's buttons under its own. The rule is added when the headers
 * are written: a route, proxied response or middleware that states its own
 * frame rule keeps it, and a policy without one gains it.
 */
export function createFramePolicy(options: FramePolicyOptions = {}): RequestHandler {
  const scenarios = HOST_SCENARIOS.filter((name) => name !== options.serviceName)
  const origins: string[] = []
  for (const entry of options.framedBy ?? []) {
    if (SCENARIO_NAME.test(entry)) {
      if (!scenarios.includes(entry)) scenarios.push(entry)
      continue
    }
    const origin = canonicalOrigin(entry)
    if (!origin || /[\s;,'"]/.test(origin)) {
      throw new Error(`${options.serviceName ?? 'scenario-ui'}: framedBy accepts scenario names and exact origins, got ${JSON.stringify(entry)}`)
    }
    origins.push(origin)
  }
  const resolvePort = options.resolvePort ?? defaultPortResolver()

  const frameAncestors = (req: Request): string => {
    const allowed = new Set(["'self'", ...origins])
    for (const name of scenarios) {
      const port = resolvePort(name)
      if (!port) continue
      for (const origin of scenarioOrigins(req, name, port)) if (SAFE_ORIGIN.test(origin)) allowed.add(origin)
    }
    return `frame-ancestors ${[...allowed].join(' ')}`
  }

  return (req, res, next) => {
    const writeHead = res.writeHead as (...args: unknown[]) => Response
    res.writeHead = ((status: number, ...rest: unknown[]) => {
      res.statusCode = status
      const headers = rest.find((value) => typeof value === 'object' && value !== null)
      if (headers) mergeHeaders(res, headers as Record<string, OutgoingHttpHeader> | OutgoingHttpHeader[])
      if (isPage(req, res) && !res.hasHeader('x-frame-options') && !hasFrameAncestors(res.getHeader('content-security-policy'))) {
        const policies = headerList(res.getHeader('content-security-policy'))
        const rule = frameAncestors(req)
        res.setHeader('Content-Security-Policy', policies.length ? [...policies, rule] : rule)
        // Browsers that know frame-ancestors ignore this one; older ones obey it.
        res.setHeader('X-Frame-Options', 'SAMEORIGIN')
      }
      return writeHead.call(res, status, ...rest.filter((value) => typeof value === 'string'))
    }) as typeof res.writeHead
    next()
  }
}

/** Node accepts an object or a flat [name, value, ...] list; repeated names in a list are one header with several values. */
function mergeHeaders(res: Response, headers: Record<string, OutgoingHttpHeader> | OutgoingHttpHeader[]): void {
  if (!Array.isArray(headers)) {
    for (const [name, value] of Object.entries(headers)) if (value !== undefined) res.setHeader(name, value)
    return
  }
  const pairs = Array.isArray(headers[0])
    ? headers as unknown as [string, OutgoingHttpHeader][]
    : headers.flatMap((name, index) => index % 2 === 0 ? [[String(name), headers[index + 1]!] as [string, OutgoingHttpHeader]] : [])
  const grouped = new Map<string, { name: string; values: string[] }>()
  for (const [name, value] of pairs) {
    const entry = grouped.get(name.toLowerCase()) ?? { name, values: [] }
    entry.values.push(...headerList(value))
    grouped.set(name.toLowerCase(), entry)
  }
  for (const { name, values } of grouped.values()) res.setHeader(name, values.length === 1 ? values[0]! : values)
}
