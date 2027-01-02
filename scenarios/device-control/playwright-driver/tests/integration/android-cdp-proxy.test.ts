import { once } from 'node:events';
import { createServer } from 'node:http';
import WebSocket, { WebSocketServer } from 'ws';
import { createAndroidCDPProxy } from '../../src/session/android-cdp-proxy';

it('keeps Android CDP messages in their original frame format and handles only the download exception locally', async () => {
  const host = createServer((_request, response) => {
    response.writeHead(200, { 'content-type': 'application/json' });
    response.end(JSON.stringify({ webSocketDebuggerUrl: 'ws://' + address + '/devtools/browser' }));
  });
  const upstream = new WebSocketServer({ server: host, path: '/devtools/browser' });
  const forwarded: string[] = [];
  upstream.on('connection', (socket) => {
    socket.on('message', (payload, binary) => {
      if (binary) {
        socket.send(payload, { binary });
        return;
      }
      forwarded.push(Buffer.isBuffer(payload) ? payload.toString('utf8') : 'invalid');
      socket.send('{"id":2,"result":{"product":"fixture"}}');
    });
  });
  host.listen(0, '127.0.0.1');
  await once(host, 'listening');
  const owner = host.address();
  if (!owner || typeof owner === 'string') throw new Error('Missing CDP fixture address');
  const address = '127.0.0.1:' + owner.port;
  let proxy: Awaited<ReturnType<typeof createAndroidCDPProxy>> | undefined;
  let socket: WebSocket | undefined;
  try {
    proxy = await createAndroidCDPProxy('http://' + address);
    socket = new WebSocket(proxy.endpoint);
    await once(socket, 'open');
    const second = new WebSocket(proxy.endpoint);
    await expect(once(second, 'open')).rejects.toThrow('401');
    const ack = once(socket, 'message');
    socket.send('{"id":1,"method":"Browser.setDownloadBehavior"}');
    expect(await ack).toEqual([Buffer.from('{"id":1,"result":{}}'), false]);
    const relay = once(socket, 'message');
    const query = '{"id":2,"method":"Browser.getVersion"}';
    socket.send(query);
    expect(await relay).toEqual([Buffer.from('{"id":2,"result":{"product":"fixture"}}'), false]);
    const echo = once(socket, 'message');
    const binary = Buffer.from([0, 1, 255]);
    socket.send(binary);
    expect(await echo).toEqual([binary, true]);
    expect(forwarded).toEqual([query]);
  } finally {
    socket?.terminate();
    for (const peer of upstream.clients) peer.terminate();
    await proxy?.close();
    await new Promise<void>((done) => upstream.close(() => done()));
    await new Promise<void>((done) => host.close(() => done()));
  }
});

it('rejects a WebView debugger that points away from its own forward', async () => {
  let requests = 0;
  const host = createServer((_, response) => {
    requests += 1;
    if (requests === 1) {
      response.writeHead(302, { Location: '/other' });
      response.end();
      return;
    }
    response.end(JSON.stringify({ webSocketDebuggerUrl: 'ws://127.0.0.1:1/devtools/browser' }));
  });
  host.listen(0, '127.0.0.1');
  await once(host, 'listening');
  try {
    const owner = host.address();
    if (!owner || typeof owner === 'string') throw new Error('missing fixture address');
    const endpoint = 'http://127.0.0.1:' + owner.port;
    await expect(createAndroidCDPProxy(endpoint)).rejects.toThrow();
    expect(requests).toBe(1);
    await expect(createAndroidCDPProxy(endpoint)).rejects.toThrow('does not match');
    await expect(createAndroidCDPProxy(endpoint + '/other')).rejects.toThrow('loopback');
    expect(requests).toBe(2);
  } finally {
    await new Promise<void>((done) => host.close(() => done()));
  }
});
