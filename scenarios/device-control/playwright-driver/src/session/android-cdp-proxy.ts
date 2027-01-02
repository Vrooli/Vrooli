import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import type { IncomingMessage } from 'node:http';
import WebSocket, { WebSocketServer, type RawData } from 'ws';

/**
 * Playwright configures browser downloads during connectOverCDP. Android's
 * app-owned WebView has no browser-context download manager. Acknowledge
 * that single command locally and relay everything else without recoding.
 * There is one private, single-use socket and no second discovery server.
 */
export async function createAndroidCDPProxy(
  endpoint: string
): Promise<{ endpoint: string; close: () => Promise<void> }> {
  const route = new URL(endpoint);
  if (
    route.protocol !== 'http:' ||
    route.hostname !== '127.0.0.1' ||
    !route.port ||
    route.href !== route.origin + '/'
  ) {
    throw new Error('Android WebView needs a loopback ADB forward');
  }
  const response = await fetch(new URL('/json/version', route), {
    redirect: 'error',
    signal: AbortSignal.timeout(3000),
  });
  if (!response.ok) throw new Error('Android CDP version discovery failed');
  const version: unknown = await response.json();
  if (
    !version ||
    typeof version !== 'object' ||
    !('webSocketDebuggerUrl' in version) ||
    typeof version.webSocketDebuggerUrl !== 'string'
  ) {
    throw new Error('Android CDP version discovery omitted webSocketDebuggerUrl');
  }
  const upstreamURL = new URL(version.webSocketDebuggerUrl);
  if (
    upstreamURL.protocol !== 'ws:' ||
    upstreamURL.host !== route.host ||
    upstreamURL.username ||
    upstreamURL.password ||
    upstreamURL.search ||
    upstreamURL.hash ||
    !/^\/devtools\/browser(?:\/[A-Za-z0-9_-]+)?$/.test(upstreamURL.pathname)
  ) {
    throw new Error('Android WebView debugger does not match the ADB forward');
  }

  const path = '/devtools/browser/' + randomUUID();
  let claimed = false;
  const server = new WebSocketServer({
    host: '127.0.0.1',
    port: 0,
    path,
    verifyClient: ({ req }: { req: IncomingMessage }): boolean => {
      if (claimed || req.headers.origin || req.url !== path) return false;
      claimed = true;
      return true;
    },
  });
  await once(server, 'listening');
  const address = server.address();
  if (!address || typeof address === 'string') {
    server.close();
    throw new Error('Android CDP could not bind a local socket');
  }
  server.on('connection', (client) => {
    const upstream = new WebSocket(upstreamURL, { handshakeTimeout: 3000 });
    const pending: { data: RawData; binary: boolean }[] = [];
    const close = (): void => {
      if (upstream.readyState < WebSocket.CLOSING) upstream.terminate();
      if (client.readyState < WebSocket.CLOSING) client.terminate();
    };
    client.on('close', close);
    client.on('error', close);
    upstream.on('close', close);
    upstream.on('error', close);
    upstream.on('open', () => {
      for (const { data, binary } of pending.splice(0)) upstream.send(data, { binary });
    });
    client.on('message', (data, binary) => {
      if (!binary && Buffer.isBuffer(data)) {
        try {
          const message: unknown = JSON.parse(data.toString('utf8'));
          if (
            message &&
            typeof message === 'object' &&
            'method' in message &&
            message.method === 'Browser.setDownloadBehavior' &&
            'id' in message &&
            typeof message.id === 'number'
          ) {
            client.send(JSON.stringify({ id: message.id, result: {} }));
            return;
          }
        } catch {
          // Leave message validation to the device.
        }
      }
      if (upstream.readyState === WebSocket.OPEN) upstream.send(data, { binary });
      else if (upstream.readyState === WebSocket.CONNECTING && pending.length < 32)
        pending.push({ data, binary });
      else close();
    });
    upstream.on('message', (data, binary) => {
      if (client.readyState === WebSocket.OPEN) client.send(data, { binary });
    });
  });
  let closing: Promise<void> | undefined;
  const close = (): Promise<void> => {
    closing ??= new Promise<void>((resolve) => {
      claimed = true;
      for (const socket of server.clients) socket.terminate();
      server.close(() => resolve());
    });
    return closing;
  };
  return { endpoint: 'ws://127.0.0.1:' + address.port + path, close };
}
