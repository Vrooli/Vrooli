import { createServer, type Server } from 'node:http'
import * as net from 'node:net'
import { once } from 'node:events'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { proxyWebSocketUpgrade } from '../../server/proxy.js'
import { refuseUpgrade } from '../../server/origin-policy.js'
import { createLocalPortProxy } from '../../server/local-port-proxy.js'

/**
 * An HTTP server leaves its half of an upgraded connection open after the peer
 * closes, and the reverse. These clients never close theirs, so only the server
 * can let go of the connection.
 */
const servers: net.Server[] = []
const clients: net.Socket[] = []
afterEach(async () => {
  for (const client of clients.splice(0)) client.destroy()
  for (const server of servers.splice(0)) await new Promise((resolve) => server.close(resolve))
  vi.restoreAllMocks()
})

async function listen<T extends net.Server>(server: T): Promise<number> {
  servers.push(server)
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  return (server.address() as net.AddressInfo).port
}

function handshake(port: number, headers: Record<string, string> = {}): string {
  const all = { Host: `127.0.0.1:${port}`, Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==', ...headers }
  return `GET /ws HTTP/1.1\r\n${Object.entries(all).map(([name, value]) => `${name}: ${value}\r\n`).join('')}\r\n`
}

/** Send a handshake and keep our side open; resolves with what the server said before it ended. */
async function connect(port: number, headers?: Record<string, string>): Promise<{ client: net.Socket; answer: string }> {
  const client = net.connect({ port, host: '127.0.0.1', allowHalfOpen: true })
  clients.push(client)
  let answer = ''
  client.on('data', (chunk) => { answer += String(chunk) })
  client.on('error', () => {})
  client.write(handshake(port, headers))
  await once(client, 'end')
  return { client, answer }
}

const openConnections = (server: Server) => new Promise<number>((resolve, reject) =>
  server.getConnections((error, count) => error ? reject(error) : resolve(count)))

type Upgrade = (req: Parameters<typeof proxyWebSocketUpgrade>[0], socket: net.Socket, head: Buffer) => void
async function pageServer(upgrade: Upgrade): Promise<{ server: Server; port: number }> {
  const server = createServer()
  server.on('upgrade', (req, socket, head) => upgrade(req, socket as net.Socket, head))
  return { server, port: await listen(server) }
}

describe('connections the server is done with', () => {
  it.each<[string, Upgrade, string, Record<string, string>?]>([
    ['no usable API port', (req, socket, head) => proxyWebSocketUpgrade(req, socket, head, { apiPort: 'invalid' }), '502 Bad Gateway'],
    ['an API that is not running', (req, socket, head) => proxyWebSocketUpgrade(req, socket, head, { apiPort: 1 }), '502 Bad Gateway'],
    ['a foreign page', (req, socket, head) => proxyWebSocketUpgrade(req, socket, head, { apiPort: 1 }), '403 Forbidden', { Origin: 'http://elsewhere.example' }],
    ['a server that refuses by itself', (_req, socket) => refuseUpgrade(socket, 'not here'), '403 Forbidden'],
    ['a local port without a capability', (req, socket, head) => { req.url = '/_local/4000/'; createLocalPortProxy().handleUpgrade(req, socket, head) }, '403 Forbidden'],
  ])('answers and lets go: %s', async (_name, upgrade, status, headers) => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const { server, port } = await pageServer(upgrade)
    const { answer } = await connect(port, headers)
    expect(answer).toContain(`HTTP/1.1 ${status}`)
    await vi.waitFor(async () => expect(await openConnections(server)).toBe(0), { timeout: 4_000 })
  }, 10_000)

  it('delivers everything the API said, then lets go when the API closes', async () => {
    const bytes = 'x'.repeat(2_000_000)
    const api = createServer()
    api.on('upgrade', (_req, socket) => { socket.end(`HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n${bytes}`) })
    const apiPort = await listen(api)
    const { server, port } = await pageServer((req, socket, head) => proxyWebSocketUpgrade(req, socket, head, { apiPort }))
    const { answer } = await connect(port)
    expect(answer.split('\r\n\r\n')[1]).toHaveLength(bytes.length)
    await vi.waitFor(async () => expect(await openConnections(server)).toBe(0), { timeout: 4_000 })
  }, 10_000)

  it('survives a client that resets the connection while it is being refused', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const { server, port } = await pageServer((_req, socket) => {
      refuseUpgrade(socket, 'not here')
      socket.emit('error', Object.assign(new Error('read ECONNRESET'), { code: 'ECONNRESET' }))
    })
    const client = net.connect(port, '127.0.0.1')
    clients.push(client)
    client.on('error', () => {})
    client.resume()
    client.write(handshake(port))
    await once(client, 'close')
    expect(await openConnections(server)).toBe(0)
  })
})
