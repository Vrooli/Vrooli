import type { IncomingMessage, OutgoingHttpHeaders } from 'node:http'

/** Whether a socket address belongs to this computer (127.0.0.0/8 or ::1). */
export function isLoopbackAddress(address: string | undefined): boolean {
  const normalized = plainAddress(address)
  if (normalized === '::1') return true
  const octets = normalized.split('.')
  return octets.length === 4 && octets[0] === '127' && octets.every((octet) => /^\d{1,3}$/.test(octet) && Number(octet) <= 255)
}

function plainAddress(address: string | undefined): string {
  return (address ?? '').toLowerCase().replace(/^::ffff:(?=\d+\.)/, '')
}

/** The address of whoever opened this connection, or 'unknown', which no reader takes for this computer. */
export function socketAddress(req: Pick<IncomingMessage, 'socket'>): string {
  return plainAddress(req.socket?.remoteAddress) || 'unknown'
}

/**
 * Who is asking, as one address. Every proxy hop reaches its upstream over
 * loopback, so without this an API sees each caller as this computer.
 *
 * A connection from another device is described by its socket alone. One from
 * this computer may be a relay (cloudflared, or another scenario's page
 * server) that already names the outside caller, so an address it supplies is
 * kept: replacing it would turn that caller into a local one at the second
 * hop. The value is never extended to a list, because readers refuse a list
 * they cannot attribute.
 */
export function clientAddress(req: Pick<IncomingMessage, 'headers' | 'socket'>, peer = socketAddress(req)): string {
  const supplied = isLoopbackAddress(peer) ? String(req.headers['x-forwarded-for'] ?? '').trim() : ''
  return supplied || peer
}

/** Write the caller's address, dropping what a device in the network wrote about itself. */
export function setClientAddress(headers: OutgoingHttpHeaders, req: Pick<IncomingMessage, 'headers' | 'socket'>, peer = socketAddress(req)): void {
  headers['x-forwarded-for'] = clientAddress(req, peer)
  if (isLoopbackAddress(peer)) return
  delete headers['x-real-ip']
  delete headers.forwarded
}

/** Whether a Host value names this computer (localhost, 127.0.0.0/8 or ::1, with or without a port). */
function isLoopbackName(authority: string): boolean {
  const name = authority.trim().toLowerCase().replace(/^(\[.*\]|[^:]*):\d*$/, '$1').replace(/^\[(.*)\]$/, '$1')
  return name === 'localhost' || isLoopbackAddress(name)
}

/**
 * Write the name the browser used, as one name. Every hop replaces Host with
 * its upstream's loopback address, so a website whose name points at this
 * computer would look local after the second hop.
 *
 * A name that is not this computer's therefore stays, once a relay on this
 * computer has stated it. A supplied name that claims to be local is never
 * taken over from a request that arrived under another one: a website can
 * write that header itself.
 */
export function setForwardedHost(headers: OutgoingHttpHeaders, req: Pick<IncomingMessage, 'headers' | 'socket'>, peer = socketAddress(req)): void {
  const own = req.headers.host
  const supplied = isLoopbackAddress(peer) && (!own || isLoopbackName(own))
    ? String(req.headers['x-forwarded-host'] ?? '').split(',').map((name) => name.trim())
    : []
  const name = supplied.find((candidate) => candidate && !isLoopbackName(candidate)) ?? own
  if (name) headers['x-forwarded-host'] = name
  else delete headers['x-forwarded-host']
}
