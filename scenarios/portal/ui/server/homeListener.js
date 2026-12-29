import { EventEmitter } from 'node:events'
import { readFileSync } from 'node:fs'
import { createServer as createHttpServer } from 'node:http'
import { createServer as createHttpsServer } from 'node:https'
import { networkInterfaces } from 'node:os'

export function lanBindAddresses(interfaces = networkInterfaces()) {
  const addresses = new Set()
  for (const entries of Object.values(interfaces)) {
    for (const entry of entries ?? []) {
      if (entry && entry.family === 'IPv4' && !entry.internal && entry.address) addresses.add(entry.address)
    }
  }
  return [...addresses].sort()
}

class GatewayListener extends EventEmitter {
  constructor(servers) {
    super()
    this.servers = servers
    for (const server of servers) {
      for (const event of ['upgrade', 'error', 'listening']) {
        server.on(event, (...args) => {
          if (event === 'error' || event === 'listening') {
            this.emit(event, ...args)
            return
          }
          this.emit(event, ...args)
        })
      }
    }
  }

  close(callback) {
    let remaining = this.servers.length
    if (remaining === 0) {
      callback?.()
      return
    }
    let finished = false
    const done = () => {
      remaining -= 1
      if (remaining === 0 && !finished) {
        finished = true
        callback?.()
      }
    }
    for (const server of this.servers) {
      if (!server.listening) {
        done()
        continue
      }
      server.close(done)
    }
  }
}

// One UI gateway owns pages, catalogue RPCs and child application sockets.
// A partial TLS configuration fails closed; no certificate bypass or downgrade.
// With TLS configured, the secure listener serves the LAN on each non-loopback
// IPv4 address while plain HTTP stays loopback-only for host health checks and
// local owner components. Both listeners use the same lifecycle UI_PORT. A
// loopback host means that Portal stays on this computer, with or without TLS.
export function createHomeListener(handler, {
  env = process.env,
  readFile = readFileSync,
  createHttp = createHttpServer,
  createHttps = createHttpsServer,
  interfaces = networkInterfaces(),
} = {}) {
  const cert = env.PORTAL_TLS_CERT_FILE
  const key = env.PORTAL_TLS_KEY_FILE
  if (Boolean(cert) !== Boolean(key)) throw new Error('Portal TLS requires both certificate and key files')
  if (!cert) {
    return {
      secure: false,
      listen: (port, host, ready) => createHttp(handler).listen(port, host, ready),
    }
  }
  const tlsOptions = { cert: readFile(cert), key: readFile(key), minVersion: 'TLSv1.2' }
  const lanAddresses = lanBindAddresses(interfaces)
  if (lanAddresses.length === 0) throw new Error('Portal TLS requires a non-loopback IPv4 LAN address')
  // Node's net.Server owns one listening handle; use a separate HTTPS server
  // per LAN address so every private interface is reachable on the same port
  // while loopback keeps plain HTTP for local health checks.
  const lanServers = lanAddresses.map(() => createHttps(tlsOptions, handler))
  const loopback = createHttp(handler)
  const servers = [...lanServers, loopback]
  return {
    secure: true,
    listen(port, host, ready) {
      if (host === '127.0.0.1' || host === '::1') return loopback.listen(port, host, ready)
      const gateway = new GatewayListener(servers)
      let pending = 1 + lanAddresses.length
      let readyCalled = false
      const done = () => {
        pending -= 1
        if (pending === 0 && !readyCalled) {
          readyCalled = true
          ready?.()
        }
      }
      lanServers.forEach((server, index) => server.listen(port, lanAddresses[index], done))
      loopback.listen(port, '127.0.0.1', done)
      return gateway
    },
  }
}
