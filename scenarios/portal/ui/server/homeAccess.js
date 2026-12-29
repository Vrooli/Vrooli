import { BlockList, isIP } from 'node:net'
import { networkInterfaces } from 'node:os'

const REMEMBERED_FOR_MS = 5000
const NOT_CHOSEN = 'This device is not one of those chosen to open apps on this computer.\n'

const loopback = new BlockList()
loopback.addSubnet('127.0.0.0', 8, 'ipv4')
loopback.addAddress('::1', 'ipv6')

const plain = address => String(address ?? '').toLowerCase().replace(/^::ffff:(?=\d+\.)/, '')

/** This computer's own addresses in its networks. A connection from one of them was made here. */
function addressesHere() {
  return Object.values(networkInterfaces()).flat().map(entry => plain(entry?.address))
}

/**
 * Whether Portal answers a caller at all. This computer always gets in, and so
 * does the tunnel, which connects from here. A device in the network gets in
 * only if the person chose it. Only the connection's own address counts, never
 * what the caller writes about itself.
 */
export function createHomeAccess({ apiPort, fetcher = fetch, now = Date.now, ownAddresses = addressesHere }) {
  let known = null

  function chosen() {
    if (known && now() - known.at < REMEMBERED_FOR_MS) return known.addresses
    const asked = { at: now(), addresses: read() }
    known = asked
    // A failure is not remembered, so the TV gets in as soon as the API answers.
    asked.addresses.catch(() => { if (known === asked) known = null })
    return asked.addresses
  }

  async function read() {
    const response = await fetcher(`http://127.0.0.1:${apiPort}/api/v1/home-devices`, {
      signal: AbortSignal.timeout(6000),
      redirect: 'error',
    })
    if (!response.ok) throw new Error('The chosen devices are unreadable')
    const { devices } = await response.json()
    return new Set(devices.map(device => device.address))
  }

  return async function admits(req) {
    const address = plain(req.socket?.remoteAddress)
    const family = isIP(address)
    if (!family) return false
    if (loopback.check(address, family === 4 ? 'ipv4' : 'ipv6') || ownAddresses().includes(address)) return true
    try {
      return (await chosen()).has(address)
    } catch {
      return false
    }
  }
}

/** A request handler that nothing gets past unless the caller is admitted. */
export function guardRequests(admits, handler) {
  return (req, res) => {
    admits(req).then(admitted => {
      if (admitted) return handler(req, res)
      res.writeHead(403, { 'content-type': 'text/plain; charset=utf-8', 'cache-control': 'no-store', connection: 'close' })
      res.end(NOT_CHOSEN)
    }).catch(() => res.destroy())
  }
}

/** The same for WebSockets. */
export function guardUpgrades(admits, handler) {
  return (req, socket, head) => {
    // The caller may leave while the choice is still being read.
    socket.on('error', () => socket.destroy())
    admits(req).then(admitted => {
      if (admitted) return handler(req, socket, head)
      socket.end('HTTP/1.1 403 Forbidden\r\nConnection: close\r\nContent-Length: 0\r\n\r\n')
    }).catch(() => socket.destroy())
  }
}
