/**
 * Proxy middleware
 *
 * Functions for proxying HTTP requests from UI server to API server.
 * Follows scenario-auditor secure_tunnel.go rules.
 */

import * as http from 'node:http'
import * as net from 'node:net'
import { randomUUID } from 'node:crypto'
import type { Request, Response, NextFunction, RequestHandler } from 'express'
import { HOP_BY_HOP_HEADERS, DEFAULT_PROXY_TIMEOUT, LOOPBACK_HOST } from '../shared/constants.js'
import type { ProxyOptions, WebSocketProxyOptions } from '../shared/types.js'
import { parsePort } from '../shared/utils.js'
import { resolveProxyAgent } from './agent.js'
import { closeSocket } from './close-socket.js'
import { setClientAddress, setForwardedHost, socketAddress } from './client-address.js'
import { withoutAddressFrameRule } from './frame-rule.js'
import { BROWSER_CONTEXT_HEADERS, isCorsResponseHeader, SAME_ORIGIN_POLICY } from './origin-policy.js'

function mergeVary(res: Response, upstream: string | string[]): void {
  const current = res.getHeader('Vary')
  const split = (value: unknown) => (Array.isArray(value) ? value.join(',') : String(value ?? ''))
    .split(',').map((item) => item.trim()).filter(Boolean)
  const merged: string[] = []
  for (const item of [...split(current), ...split(upstream)]) {
    if (!merged.some((existing) => existing.toLowerCase() === item.toLowerCase())) merged.push(item)
  }
  if (merged.length > 0) res.setHeader('Vary', merged.includes('*') ? '*' : merged.join(', '))
}

/**
 * Content types of calls that stay open, and quiet, for as long as their work
 * runs: Connect and gRPC streams, server-sent events, newline-delimited JSON. A
 * long job watch sends one frame, then nothing for minutes.
 */
const STREAMING_CONTENT_TYPE = /^(application\/connect\+|application\/grpc|text\/event-stream|application\/(x-)?ndjson|application\/jsonl)/i
const PROXY_FAILURES = {
  invalid_request: {
    status: 400,
    category: 'validation',
    message: 'Cannot forward consumed request body',
    recovery: 'Send the request through a route that preserves its body',
  },
  upstream_failed: {
    status: 502,
    category: 'dependency',
    message: 'An upstream service failed to complete the request',
    recovery: 'Retry shortly; if the problem continues, check the service logs',
  },
  dependency_timeout: {
    status: 504,
    category: 'dependency',
    message: 'The dependency did not respond before the request timed out',
    recovery: 'Retry shortly; if the problem continues, check dependency health',
  },
  internal_error: {
    status: 500,
    category: 'internal',
    message: 'The operation failed',
    recovery: 'Share the request reference with server logs',
  },
} as const
type ProxyFailureCode = keyof typeof PROXY_FAILURES

function firstValue(value: string | string[] | undefined): string {
  return (Array.isArray(value) ? value[0] : value) ?? ''
}

function ensureRequestID(req: Request, res: Response): string {
  const incoming = firstValue(req.headers['x-request-id']).trim()
  const requestID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$/.test(incoming) ? incoming : randomUUID()
  req.headers['x-request-id'] = requestID
  res.setHeader('X-Request-ID', requestID)
  return requestID
}

function logProxyFailure(
  requestID: string,
  operation: string,
  code: ProxyFailureCode,
  responseStatus: number,
  cause: Error,
): void {
  const failure = PROXY_FAILURES[code]
  console.error(JSON.stringify({
    event: 'api_failure', operation, request_id: requestID, error_code: code,
    category: failure.category, retry: false, failure_status: failure.status, response_status: responseStatus,
    transport: 'http_proxy', connect_code: '', operation_id: '',
    cause_type: cause.name, cause: cause.message,
  }))
}

function writeProxyFailure(
  res: Response,
  requestID: string,
  code: ProxyFailureCode,
  details?: string,
): void {
  const failure = PROXY_FAILURES[code]
  res.setHeader('Cache-Control', 'no-store')
  res.setHeader('X-Request-ID', requestID)
  res.status(failure.status).json({
    message: failure.message, code, category: failure.category, recovery: failure.recovery, retry: false,
    ...(details ? { details } : {}),
  })
}

/**
 * Express can set req.body to {} even if the parser skipped the media type.
 * The stream is authoritative while it is readable. Only reconstruct bytes
 * when a parser consumed a framed body, before http.request commits headers.
 */
function prepareRequestBody(req: Request, headers: http.OutgoingHttpHeaders): Buffer | undefined {
  const length = req.headers['content-length']
  const chunked = req.headers['transfer-encoding'] !== undefined
  delete headers['transfer-encoding']
  if (length === undefined) delete headers['content-length']
  else headers['content-length'] = length
  if (req.readable) {
    // Node does not choose chunked framing by default for every method.
    if (chunked) headers['transfer-encoding'] = 'chunked'
    return
  }
  if (!chunked && !Number(length)) return

  let body: Buffer
  if (Buffer.isBuffer(req.body)) {
    body = req.body
  } else {
    const mediaType = req.headers['content-type']?.split(';')[0]?.trim() || 'text/plain'
    const text = req.is(['json', 'application/*+json']) ? JSON.stringify(req.body) : req.body
    if (typeof text !== 'string') throw new Error('Consumed body has no supported representation')
    body = Buffer.from(text, 'utf8')
    headers['content-type'] = `${mediaType}; charset=utf-8`
  }

  headers['content-length'] = body.byteLength
  delete headers['content-encoding']
  return body
}

/** Close a client response whose upstream failed after its headers were sent. */
function endClientResponse(res: Response, err: Error): void {
  if (!res.destroyed && typeof res.destroy === 'function') {
    res.destroy(err)
  }
}

/** True when the request itself says it opens a stream (Connect streaming body, or Accept: text/event-stream). */
export function isStreamingRequest(headers: http.IncomingHttpHeaders): boolean {
  return STREAMING_CONTENT_TYPE.test(firstValue(headers['content-type']).trim()) ||
    firstValue(headers.accept).toLowerCase().includes('text/event-stream')
}

/** True when the upstream response marks itself as a stream. */
export function isStreamingResponse(headers: http.IncomingHttpHeaders): boolean {
  return STREAMING_CONTENT_TYPE.test(firstValue(headers['content-type']).trim())
}

/**
 * Proxy a request to the API server
 *
 * Forwards an HTTP request from the UI server to the API server using Node's
 * http.request (not fetch/axios). Properly handles streaming, headers, timeouts.
 *
 * This follows the pattern required by scenario-auditor/api/rules/ui/secure_tunnel.go
 *
 * @param req - Express request object
 * @param res - Express response object
 * @param targetPath - Path to request on API server
 * @param options - Proxy options
 * @returns Promise that resolves when proxying completes
 *
 * @example
 * ```typescript
 * app.use('/api', async (req, res) => {
 *   await proxyToApi(req, res, req.url, {
 *     apiPort: 8080,
 *     apiHost: 'localhost'
 *   })
 * })
 * ```
 */
// DOC: docs/api/server.md#proxytoapi
export function proxyToApi(
  req: Request,
  res: Response,
  targetPath: string,
  options: ProxyOptions
): Promise<void> {
  return proxyHttpRequest(req, res, targetPath, options, writeProxyFailure)
}

/** Embedded routes keep their established error responses over the same HTTP transport. */
export async function proxyHttpRequest(
  req: Request,
  res: Response,
  targetPath: string,
  options: ProxyOptions,
  respondToFailure: typeof writeProxyFailure,
): Promise<void> {
  const {
    apiPort,
    apiHost = LOOPBACK_HOST,
    timeout = DEFAULT_PROXY_TIMEOUT,
    headers: additionalHeaders = {},
    verbose = false,
    keepAlive = true,
    agent,
    crossOriginRelay = false,
  } = options
  const requestID = ensureRequestID(req, res)

  // Parse port
  const port = parsePort(apiPort)
  if (!port) {
    const code = 'upstream_failed'
    const cause = new Error('Invalid API_PORT configuration')
    logProxyFailure(requestID, `proxy.${req.method.toLowerCase()}`, code, PROXY_FAILURES[code].status, cause)
    respondToFailure(res, requestID, code, cause.message)
    return
  }

  const portNumber = Number.parseInt(port, 10)

  // Build headers
  const proxyHeaders: http.OutgoingHttpHeaders = {}

  // Copy request headers, filtering hop-by-hop headers. A relay to another
  // origin also drops the browser context: its own origin policy admitted the
  // request, and the upstream would otherwise judge the relay's origin.
  for (const [key, value] of Object.entries(req.headers)) {
    const lowerKey = key.toLowerCase()
    if (HOP_BY_HOP_HEADERS.has(lowerKey) || (crossOriginRelay && BROWSER_CONTEXT_HEADERS.has(lowerKey))) {
      continue
    }
    proxyHeaders[key] = value
  }

  setClientAddress(proxyHeaders, req)

  // Normalize before setting the routed authority, request ID and framing.
  // Node folds field names, so a second spelling must not override them.
  const extra = typeof additionalHeaders === 'function' ? additionalHeaders(req) : additionalHeaders
  for (const [name, value] of Object.entries(extra)) {
    const key = name.toLowerCase()
    if (HOP_BY_HOP_HEADERS.has(key) || (crossOriginRelay && BROWSER_CONTEXT_HEADERS.has(key))) continue
    proxyHeaders[key] = value
  }
  proxyHeaders.host = `${net.isIPv6(apiHost) ? `[${apiHost}]` : apiHost}:${portNumber}`
  proxyHeaders['x-request-id'] = requestID

  // After the additional headers: a scenario cannot state this name itself.
  setForwardedHost(proxyHeaders, req)

  let body: Buffer | undefined
  try {
    body = prepareRequestBody(req, proxyHeaders)
  } catch {
    const code = 'invalid_request'
    // Parser exceptions can contain payload data. Only record the fixed reason.
    logProxyFailure(requestID, `proxy.${req.method.toLowerCase()}`, code, 400, new Error(PROXY_FAILURES[code].message))
    respondToFailure(res, requestID, code)
    return
  }

  // Ensure accept header
  if (!proxyHeaders.accept) {
    proxyHeaders.accept = 'application/json'
  }

  if (verbose) {
    console.log(`[proxy] ${req.method} ${req.path} -> ${apiHost}:${portNumber}`)
  }

  const resolvedAgent = resolveProxyAgent({ agent, keepAlive })
  // The timeout is the longest the upstream may stay silent. A stream is silent
  // between its frames for as long as its work takes, so it gets no limit; unary
  // calls keep theirs, and a stream that dies is still ended (below).
  const requestTimeout = isStreamingRequest(req.headers) ? 0 : timeout

  return new Promise<void>((resolve) => {
    let settled = false
    let clientDisconnected = false
    const finish = () => {
      if (settled) return
      settled = true
      resolve()
    }
    const proxyReq = http.request(
      {
        hostname: apiHost,
        port: portNumber,
        path: targetPath,
        method: req.method,
        headers: proxyHeaders,
        timeout: requestTimeout,
        agent: resolvedAgent,
      },
      (proxyRes: http.IncomingMessage) => {
        // Set status code
        res.status(proxyRes.statusCode ?? 500)
        // Diagnostic marker for request path visibility in clients/logs.
        res.setHeader('X-Vrooli-Proxy-Hop', 'ui-proxy')

        // Copy response headers, filtering hop-by-hop headers. CORS headers
        // belong to the browser-facing server's origin policy, which has
        // already written them; an upstream's own CORS answer (often `*`)
        // must not widen it. Vary is merged so the policy's Origin survives.
        const upstreamHeaders = crossOriginRelay ? withoutAddressFrameRule(proxyRes.headers) : proxyRes.headers
        for (const [key, value] of Object.entries(upstreamHeaders)) {
          const lowerKey = key.toLowerCase()
          if (HOP_BY_HOP_HEADERS.has(lowerKey) || isCorsResponseHeader(lowerKey) || lowerKey === 'x-request-id') {
            continue
          }
          if (value === undefined || value === null) {
            continue
          }
          if (lowerKey === 'vary') {
            mergeVary(res, value)
            continue
          }
          res.setHeader(key, value)
        }

        if (isStreamingResponse(proxyRes.headers)) {
          proxyReq.setTimeout(0)
        }

        // Stream response body
        proxyRes.pipe(res)

        // An upstream that dies mid-body must end the client's response, not leave
        // it open: the client then sees a closed stream instead of waiting forever.
        proxyRes.on('close', () => {
          if (!proxyRes.complete) {
            const failure = new Error('API closed the response before it finished')
            if (!clientDisconnected) {
              const responseID = firstValue(proxyRes.headers['x-request-id']) || requestID
              logProxyFailure(responseID, `proxy.${req.method.toLowerCase()}`, 'upstream_failed', proxyRes.statusCode ?? 502, failure)
              endClientResponse(res, failure)
            }
            finish()
          }
        })

        proxyRes.on('end', finish)
      }
    )

    // Handle proxy request errors
    proxyReq.on('error', (err: Error) => {
      if (clientDisconnected) { finish(); return }
      const timedOut = err.name === 'TimeoutError' || (err as NodeJS.ErrnoException).code === 'ETIMEDOUT'
      const code = timedOut ? 'dependency_timeout' : 'upstream_failed'
      const status = PROXY_FAILURES[code].status
      logProxyFailure(requestID, `proxy.${req.method.toLowerCase()}`, code, status, err)

      if (!res.headersSent) {
        res.setHeader('X-Vrooli-Error-Hop', 'ui-proxy')
        respondToFailure(res, requestID, code)
      } else {
        // The status line is already out, so a 502 is impossible: close the stream.
        endClientResponse(res, err)
      }

      finish()
    })

    // A client that goes away takes its stream with it: stop the upstream work
    // the proxy would otherwise keep reading for nobody.
    res.on?.('close', () => {
      if (!res.writableFinished) {
        clientDisconnected = true
        proxyReq.destroy()
        finish()
      }
    })

    // Handle timeout
    proxyReq.on('timeout', () => {
      const timeoutError = new Error('Request to API timed out')
      timeoutError.name = 'TimeoutError'
      proxyReq.destroy(timeoutError)
    })

    if (body === undefined && req.readable) req.pipe(proxyReq)
    else proxyReq.end(body)
  })
}

/**
 * Create Express middleware for proxying API requests
 *
 * Returns a middleware function that proxies all requests to the API server.
 * Automatically handles path rewriting and error cases.
 *
 * @param options - Proxy options
 * @returns Express middleware
 *
 * @example
 * ```typescript
 * const proxyMiddleware = createProxyMiddleware({
 *   apiPort: process.env.API_PORT || 8080,
 *   apiHost: 'localhost',
 *   verbose: true
 * })
 *
 * app.use('/api', proxyMiddleware)
 * ```
 */
// DOC: docs/api/server.md#createproxymiddleware
export function createProxyMiddleware(options: ProxyOptions): RequestHandler {
  return async (req: Request, res: Response, _next: NextFunction) => {
    try {
      // Construct full path (preserves query params, etc.)
      const fullPath = req.url.startsWith('/api') ? req.url : `/api${req.url}`

      await proxyToApi(req, res, fullPath, options)
    } catch (error) {
      const cause = error instanceof Error ? error : new Error('Unknown proxy error')
      const requestID = ensureRequestID(req, res)
      logProxyFailure(requestID, `proxy.${req.method.toLowerCase()}`, 'internal_error', 500, cause)

      if (!res.headersSent) {
        writeProxyFailure(res, requestID, 'internal_error')
      } else {
        res.destroy(cause)
      }
    }
  }
}

/**
 * Proxy WebSocket upgrade request
 *
 * Handles WebSocket upgrade requests by establishing a TCP tunnel between
 * the client and API server. This preserves the WebSocket protocol intact.
 *
 * @param req - HTTP upgrade request
 * @param clientSocket - Client socket
 * @param head - Initial data buffer
 * @param options - Proxy options
 *
 * @example
 * ```typescript
 * server.on('upgrade', (req, socket, head) => {
 *   if (req.url?.startsWith('/ws')) {
 *     proxyWebSocketUpgrade(req, socket, head, {
 *       apiPort: process.env.API_PORT || 8080
 *     })
 *   }
 * })
 * ```
 */
// DOC: docs/api/server.md#proxywebsocketupgrade
// DOC: docs/concepts/ARCHITECTURE.md#websocket-tunneling
export function proxyWebSocketUpgrade(
  req: http.IncomingMessage,
  clientSocket: any,
  head: Buffer,
  options: WebSocketProxyOptions
): void {
  const {
    apiPort,
    apiHost = LOOPBACK_HOST,
    headers: additionalHeaders = {},
    verbose = false,
    crossOriginRelay = false,
    originPolicy = SAME_ORIGIN_POLICY,
  } = options

  // Read now: a socket that closes while the upstream connects forgets its address.
  const peer = socketAddress(req)
  const requestID = (() => {
    const headerID = firstValue(req.headers['x-request-id']).trim()
    let queryID = ''
    try {
      queryID = new URL(req.url ?? '/', 'http://localhost').searchParams.get('request_id')?.trim() ?? ''
    } catch {
      // Node has already parsed the request line; malformed URLs simply have
      // no caller-provided correlation ID.
    }
    const candidate = headerID || queryID
    return /^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$/.test(candidate) ? candidate : randomUUID()
  })()
  let failureLogged = false
  let failureResponseSent = false

  const logWebSocketFailure = (code: string, status: number, cause: Error): void => {
    if (failureLogged) return
    failureLogged = true
    console.error(JSON.stringify({
      event: 'api_failure', operation: 'proxy.websocket_upgrade', request_id: requestID,
      error_code: code, category: code === 'origin_refused' ? 'authorization' : 'dependency',
      retry: false, failure_status: status, response_status: status,
      transport: 'websocket_proxy', connect_code: '', operation_id: '',
      cause_type: cause.name, cause: cause.message,
    }))
  }

  const reject = (status: number, statusText: string, code: string, cause: Error): void => {
    if (failureResponseSent) return
    failureResponseSent = true
    logWebSocketFailure(code, status, cause)
    const body = `${cause.message}\r\n`
    closeSocket(
      clientSocket,
      `HTTP/1.1 ${status} ${statusText}\r\n` +
      'Content-Type: text/plain; charset=utf-8\r\n' +
      `Content-Length: ${Buffer.byteLength(body)}\r\n` +
      `X-Request-ID: ${requestID}\r\n` +
      'Connection: close\r\n\r\n' + body,
    )
  }

  // Browsers do not apply CORS to WebSockets: any page can open one and read
  // every frame. Refuse cross-origin handshakes before contacting upstream.
  const decision = originPolicy.evaluateUpgrade(req)
  if (decision.verdict === 'refused') {
    reject(403, 'Forbidden', 'origin_refused', new Error(decision.reason ?? 'Cross-origin WebSocket handshake refused'))
    return
  }

  const port = parsePort(apiPort)
  if (!port) {
    reject(502, 'Bad Gateway', 'upstream_failed', new Error(`Invalid API_PORT configuration: ${apiPort}`))
    return
  }

  const portNumber = Number.parseInt(port, 10)
  let clientDisconnected = false
  let upgradeEstablished = false

  if (verbose) {
    console.log(`[ws-proxy] Upgrade request: ${req.method} ${req.url} -> ${apiHost}:${portNumber}`)
    console.log(`[ws-proxy] Client headers:`, Object.keys(req.headers).join(', '))
  }

  // Establish TCP connection to API server
  const upstream = net.connect(portNumber, apiHost, () => {
    if (verbose) {
      console.log(`[ws-proxy] Connected to upstream ${apiHost}:${portNumber}`)
    }

    // Configure sockets
    upstream.setNoDelay(true)
    clientSocket.setNoDelay(true)
    upstream.setTimeout(0)
    clientSocket.setTimeout(0)

    if (typeof upstream.setKeepAlive === 'function') {
      upstream.setKeepAlive(true, 0)
    }
    if (typeof clientSocket.setKeepAlive === 'function') {
      clientSocket.setKeepAlive(true, 0)
    }

    // Build upgrade request headers
    // For WebSocket upgrades, we must preserve ALL headers including WebSocket-specific ones
    const headers: http.OutgoingHttpHeaders = {}
    for (const [key, value] of Object.entries(req.headers)) {
      if (value !== undefined && !(crossOriginRelay && BROWSER_CONTEXT_HEADERS.has(key.toLowerCase()))) {
        headers[key] = value
      }
    }

    // An origin-checked API may need to verify the browser-facing authority
    // even when this relay drops the rest of the browser context.
    if (crossOriginRelay && decision.verdict === 'same-origin' && decision.origin) {
      headers.origin = decision.origin
    }

    // Validate critical WebSocket headers are present
    const wsVersion = headers['sec-websocket-version']
    const wsKey = headers['sec-websocket-key']
    if (!wsVersion || !wsKey) {
      const missing = []
      if (!wsVersion) missing.push('Sec-WebSocket-Version')
      if (!wsKey) missing.push('Sec-WebSocket-Key')
      console.error(`[ws-proxy] Missing required WebSocket headers: ${missing.join(', ')}`)
      if (verbose) {
        console.error(`[ws-proxy] Available headers:`, Object.keys(headers))
      }
    }

    setClientAddress(headers, req, peer)

    // Add additional headers from options
    Object.assign(headers, additionalHeaders)
    headers['x-request-id'] = requestID

    // Override critical headers for proxying
    // Consumers validate the WebSocket Origin against this name.
    setForwardedHost(headers, req, peer)
    headers.host = `${net.isIPv6(apiHost) ? `[${apiHost}]` : apiHost}:${portNumber}`
    if (!headers.connection) {
      headers.connection = 'Upgrade'
    }
    if (!headers.upgrade) {
      headers.upgrade = 'websocket'
    }

    // Write HTTP upgrade request to upstream
    const requestLine = `${req.method} ${req.url} HTTP/${req.httpVersion}\r\n`
    const headerLines = Object.entries(headers)
      .flatMap(([key, value]) => {
        if (Array.isArray(value)) {
          return value.map(v => `${key}: ${v}`)
        }
        if (typeof value === 'string' && value.length > 0) {
          return [`${key}: ${value}`]
        }
        return []
      })
      .join('\r\n')

    if (verbose) {
      console.log(`[ws-proxy] Forwarding upgrade request with headers:`)
      console.log(`[ws-proxy]   Sec-WebSocket-Version: ${wsVersion}`)
      console.log(`[ws-proxy]   Sec-WebSocket-Key: ${wsKey ? '[present]' : '[missing]'}`)
      console.log(`[ws-proxy]   Connection: ${headers.connection}`)
      console.log(`[ws-proxy]   Upgrade: ${headers.upgrade}`)
    }

    upstream.write(`${requestLine}${headerLines}\r\n\r\n`)

    // Forward initial data if present
    if (head && head.length > 0) {
      if (verbose) {
        console.log(`[ws-proxy] Forwarding ${head.length} bytes of initial data`)
      }
      upstream.write(head)
    }

    // Pipe bidirectional data
    upstream.pipe(clientSocket)
    clientSocket.pipe(upstream)
  })

  // Observe the upstream status line without changing the raw tunnel. This
  // distinguishes an ordinary backend handshake rejection from a successful
  // WebSocket upgrade so connection errors can be reported accurately.
  let handshakeStatus = ''
  upstream.on('data', (chunk: Buffer) => {
    if (upgradeEstablished || handshakeStatus.includes('\r\n')) return
    handshakeStatus += chunk.toString('latin1')
    const lineEnd = handshakeStatus.indexOf('\r\n')
    if (lineEnd < 0) return
    const status = /^HTTP\/1\.[01] (\d{3})(?:\s|$)/.exec(handshakeStatus.slice(0, lineEnd))
    if (!status) return
    const statusCode = Number(status[1])
    if (statusCode === 101) {
      upgradeEstablished = true
    } else {
      const cause = new Error(`Upstream rejected the WebSocket handshake with status ${statusCode}`)
      logWebSocketFailure('upstream_rejected', statusCode, cause)
    }
  })

  // Error handling
  const teardown = (reason?: any) => {
    if (reason && verbose) {
      console.error('[ws-proxy] Tearing down:', reason)
    }
    try {
      clientSocket.destroy()
    } catch (err) {
      if (verbose) {
        console.error('[ws-proxy] Client destroy error:', err)
      }
    }
    try {
      upstream.destroy()
    } catch (err) {
      if (verbose) {
        console.error('[ws-proxy] Upstream destroy error:', err)
      }
    }
  }

  upstream.on('error', (error: Error) => {
    if (!clientDisconnected) {
      if (!upgradeEstablished) {
        reject(502, 'Bad Gateway', 'upstream_failed', error)
        upstream.destroy()
        return
      } else {
        logWebSocketFailure('upstream_failed', 502, error)
      }
    }
    teardown({ stage: 'upstream-error', message: error.message, host: apiHost, port: portNumber })
  })

  clientSocket.on('error', (error: Error) => {
    clientDisconnected = true
    if (verbose) {
      console.error(`[ws-proxy] Client socket error: ${error.message}`)
    }
    teardown({ stage: 'client-error', message: error.message })
  })

  clientSocket.on('close', (hadError: boolean) => {
    clientDisconnected = true
    if (verbose) {
      console.log(`[ws-proxy] Client closed (error: ${hadError})`)
    }
    closeSocket(upstream)
  })

  upstream.on('close', (hadError: boolean) => {
    if (!clientDisconnected && !upgradeEstablished) {
      const error = new Error(`Upstream closed before completing the WebSocket handshake${hadError ? ' with an error' : ''}`)
      reject(502, 'Bad Gateway', 'upstream_failed', error)
    }
    if (verbose) {
      console.log(`[ws-proxy] Upstream closed (error: ${hadError})`)
    }
    closeSocket(clientSocket)
  })
}
