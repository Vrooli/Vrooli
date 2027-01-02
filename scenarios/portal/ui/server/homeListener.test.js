import { EventEmitter } from 'node:events'
import { describe, expect, it, vi } from 'vitest'
import { createHomeListener, lanBindAddresses } from './homeListener.js'

function fakeServer() {
  const server = new EventEmitter()
  server.listening = false
  server.listen = vi.fn((port, host, callback) => {
    server.listening = true
    server.port = port
    server.host = host
    callback?.()
    return server
  })
  server.close = vi.fn(callback => {
    server.listening = false
    callback?.()
  })
  return server
}

describe('Portal home gateway transport', () => {
  it.each(['0.0.0.0', '127.0.0.1'])('listens on %s when the lifecycle says so', (host) => {
    const handler = vi.fn()
    const http = fakeServer()
    const createHttp = vi.fn(() => http)
    const listener = createHomeListener(handler, { env: {}, createHttp })
    expect(listener.listen(23456, host, () => {})).toBe(http)
    expect(listener.secure).toBe(false)
    expect(createHttp).toHaveBeenCalledWith(handler)
    expect(http.listen).toHaveBeenCalledWith(23456, host, expect.any(Function))
  })

  it('stays on this computer when told to, certificate or not', () => {
    const http = fakeServer()
    const lan = fakeServer()
    const listener = createHomeListener(vi.fn(), {
      env: { PORTAL_TLS_CERT_FILE: '/cert', PORTAL_TLS_KEY_FILE: '/key' },
      readFile: () => Buffer.from('fixture'),
      createHttp: () => http,
      createHttps: () => lan,
      interfaces: { eth0: [{ address: '192.168.1.25', family: 'IPv4', internal: false }] },
    })
    listener.listen(27890, '127.0.0.1', () => {})
    expect(http.listen).toHaveBeenCalledWith(27890, '127.0.0.1', expect.any(Function))
    expect(lan.listen).not.toHaveBeenCalled()
  })

  it('serves the same app with validated TLS on the LAN and loopback HTTP for host health', () => {
    const app = {}
    const http = fakeServer()
    const lanServers = []
    const createHttp = vi.fn(() => http)
    const createHttps = vi.fn(() => {
      const server = fakeServer()
      lanServers.push(server)
      return server
    })
    const readFile = vi.fn(path => Buffer.from(path === '/cert' ? 'public-certificate' : 'private-fixture'))
    const interfaces = {
      lo: [{ address: '127.0.0.1', family: 'IPv4', internal: true }],
      eth0: [{ address: '192.168.1.25', family: 'IPv4', internal: false }],
      br0: [{ address: '172.20.0.1', family: 'IPv4', internal: false }],
    }
    const listener = createHomeListener(app, {
      env: { PORTAL_TLS_CERT_FILE: '/cert', PORTAL_TLS_KEY_FILE: '/key' },
      readFile,
      createHttp,
      createHttps,
      interfaces,
    })
    const ready = vi.fn()
    const gateway = listener.listen(27890, '0.0.0.0', ready)
    expect(listener.secure).toBe(true)
    expect(createHttps).toHaveBeenCalledTimes(2)
    expect(createHttps).toHaveBeenCalledWith({ cert: Buffer.from('public-certificate'), key: Buffer.from('private-fixture'), minVersion: 'TLSv1.2' }, app)
    expect(createHttp).toHaveBeenCalledWith(app)
    expect(lanServers[0].listen).toHaveBeenCalledWith(27890, '172.20.0.1', expect.any(Function))
    expect(lanServers[1].listen).toHaveBeenCalledWith(27890, '192.168.1.25', expect.any(Function))
    expect(http.listen).toHaveBeenCalledWith(27890, '127.0.0.1', expect.any(Function))
    expect(http.listen).not.toHaveBeenCalledWith(27890, '0.0.0.0', expect.any(Function))
    expect(ready).toHaveBeenCalledOnce()
    expect(lanBindAddresses(interfaces)).toEqual(['172.20.0.1', '192.168.1.25'])
    const upgrade = vi.fn()
    gateway.on('upgrade', upgrade)
    lanServers[0].emit('upgrade', 'https-request')
    http.emit('upgrade', 'http-request')
    expect(upgrade).toHaveBeenCalledTimes(2)
    const closed = vi.fn()
    gateway.close(closed)
    expect(lanServers[0].close).toHaveBeenCalledOnce()
    expect(lanServers[1].close).toHaveBeenCalledOnce()
    expect(http.close).toHaveBeenCalledOnce()
    expect(closed).toHaveBeenCalledOnce()
  })

  it('never falls back to plaintext after partial or broken TLS setup', () => {
    for (const env of [{ PORTAL_TLS_CERT_FILE: '/cert' }, { PORTAL_TLS_KEY_FILE: '/key' }]) {
      expect(() => createHomeListener({}, { env })).toThrow('both certificate and key')
    }
    expect(() => createHomeListener({}, {
      env: { PORTAL_TLS_CERT_FILE: '/cert', PORTAL_TLS_KEY_FILE: '/key' },
      readFile: () => { throw new Error('unavailable') },
    })).toThrow('unavailable')
    expect(() => createHomeListener({}, {
      env: { PORTAL_TLS_CERT_FILE: '/cert', PORTAL_TLS_KEY_FILE: '/key' },
      readFile: () => Buffer.from('fixture'),
      createHttp: fakeServer,
      createHttps: fakeServer,
      interfaces: { lo: [{ address: '127.0.0.1', family: 'IPv4', internal: true }] },
    })).toThrow('non-loopback IPv4')
  })
})
