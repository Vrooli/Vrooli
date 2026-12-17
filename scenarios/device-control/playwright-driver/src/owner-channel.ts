import { timingSafeEqual } from 'node:crypto';
import type { IncomingMessage } from 'node:http';

// Consume credentials before spawning Chromium. Neither key belongs in a
// browser, a retained session description, an error, or a request trace.
function take(name: string): string {
  const value = process.env[name]?.trim() ?? '';
  delete process.env[name];
  return value;
}

const commandKey = Buffer.from(take('DEVICE_CONTROL_DRIVER_KEY'));
const callbackKey = take('DEVICE_CONTROL_CALLBACK_KEY');
const ownerPort = take('DEVICE_CONTROL_OWNER_PORT');

export function requireOwnerChannel(): void {
  if (!commandKey.length || !callbackKey || !/^\d+$/.test(ownerPort)) {
    throw new Error('Device Control must supply the private driver channel');
  }
}

export function admitsCommand(request: Pick<IncomingMessage, 'headers' | 'method' | 'url'>): boolean {
  if (request.method === 'GET' && request.url === '/health') return true;
  const offered = request.headers['x-device-control-driver'];
  if (typeof offered !== 'string') return false;
  const candidate = Buffer.from(offered);
  return candidate.length > 0 && candidate.length === commandKey.length &&
    timingSafeEqual(candidate, commandKey);
}

const eventPath = /^\/api\/v1\/browser\/(?:internal\/(?:history-callback|ai-navigate\/callback)|recordings\/live\/[A-Za-z0-9_-]+\/(?:action|page-event))$/;

export function callbackHeaders(address: string): Record<string, string> {
  // Unit-level transports without a server use mocked fetch. The server
  // itself refuses to start without both halves of the channel.
  if (!callbackKey) return {};
  const url = new URL(address);
  const expected = url.protocol === 'ws:' ? url.pathname === '/ws/frames' :
    url.protocol === 'http:' && eventPath.test(url.pathname);
  if (!expected || url.hostname !== '127.0.0.1' || url.port !== ownerPort ||
      url.username || url.password || url.search || url.hash) {
    throw new Error('Unexpected Device Control callback destination');
  }
  return { 'X-Device-Control-Callback': callbackKey };
}
