import { once } from 'node:events';
import { WebSocketServer, type WebSocket, type VerifyClientCallbackSync } from 'ws';
import type { FrameSource } from '../../src/frame-streaming/frame';
import { fixtureCallbackKey } from '../setup/protected-channel';
import { startJourneyDriver, TIMEOUT_MS, type JourneyResourceScope } from './support';

export async function openFrameObserver(
  resources: JourneyResourceScope
): Promise<{ url: string; nextSocket(): Promise<WebSocket> }> {
  const verifyClient: VerifyClientCallbackSync = ({ req }): boolean =>
    req.headers['x-device-control-callback'] === fixtureCallbackKey;
  const server = new WebSocketServer({
    host: '127.0.0.1',
    port: 0,
    path: '/ws/frames',
    verifyClient,
  });
  resources.add('close frame observer', async () => {
    for (const socket of server.clients) socket.terminate();
    await new Promise<void>((resolve) => server.close(() => resolve()));
  });
  await once(server, 'listening');
  const address = server.address();
  if (!address || typeof address === 'string')
    throw new Error('Frame observer did not bind a TCP port');
  await startJourneyDriver(address.port);
  return {
    url: `ws://127.0.0.1:${address.port}/ws/frames`,
    nextSocket: (): Promise<WebSocket> => nextSocket(server),
  };
}

type FrameEnvelope = {
  version: number;
  captured_at: string;
  source: FrameSource;
  timing?: { frame_bytes?: number; frame_id?: string };
};

/** Resolve with the next value `listen` produces, or reject after the shared wait timeout. */
function next<T>(what: string, listen: (done: (value: T) => void) => () => void): Promise<T> {
  return new Promise((resolve, reject) => {
    const stop = listen((value) => {
      clearTimeout(timer);
      stop();
      resolve(value);
    });
    const timer = setTimeout(() => {
      stop();
      reject(new Error(`No ${what} within ${TIMEOUT_MS.wait} ms`));
    }, TIMEOUT_MS.wait);
  });
}

const nextSocket = (server: WebSocketServer): Promise<WebSocket> =>
  next('frame stream connection', (done) => {
    server.on('connection', done);
    return () => server.off('connection', done);
  });

/** A frame packet is a 4-byte header length, a JSON envelope, then a complete JPEG. */
export function decodeFrame(packet: Buffer): { envelope: FrameEnvelope; jpeg: Buffer } | undefined {
  if (packet.length < 5) return;
  const length = packet.readUInt32BE(0);
  if (length <= 0 || length > packet.length - 4) return;
  const jpeg = packet.subarray(4 + length);
  if (
    jpeg.length < 4 ||
    jpeg[0] !== 0xff ||
    jpeg[1] !== 0xd8 ||
    jpeg.at(-2) !== 0xff ||
    jpeg.at(-1) !== 0xd9
  )
    return;
  return {
    envelope: JSON.parse(packet.subarray(4, 4 + length).toString()) as FrameEnvelope,
    jpeg,
  };
}

export const nextFrame = (
  socket: WebSocket
): Promise<NonNullable<ReturnType<typeof decodeFrame>>> =>
  next('valid frame', (done) => {
    const received = (packet: Buffer): void => {
      const frame = decodeFrame(packet);
      if (frame) done(frame);
    };
    socket.on('message', received);
    return () => socket.off('message', received);
  });
