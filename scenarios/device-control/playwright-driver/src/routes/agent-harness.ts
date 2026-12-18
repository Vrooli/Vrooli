import type { IncomingMessage, ServerResponse } from 'node:http';
import { createBrokerHarness, type Adapter } from '../agentaccess/playwright-mcp-adapter';

const MAX_FRAME = 2 << 20;
type Frame = Record<string, unknown>;

// This channel is scoped to one authenticated driver request. There is no
// caller-specified callback, browser handle, reusable authority or session map.
async function* frames(request: IncomingMessage): AsyncGenerator<Frame> {
  let bytes = 0;
  let chunks: Buffer[] = [];
  for await (const part of request) {
    const chunk = part as Buffer;
    let offset = 0;
    while (offset < chunk.length) {
      const end = chunk.indexOf(10, offset);
      const slice = chunk.subarray(offset, end === -1 ? chunk.length : end);
      bytes += slice.length;
      if (bytes > MAX_FRAME) throw new Error('Oversized harness request');
      chunks.push(slice);
      if (end === -1) break;
      const frame = JSON.parse(Buffer.concat(chunks, bytes).toString('utf8')) as Frame;
      bytes = 0;
      chunks = [];
      offset = end + 1;
      yield frame;
    }
  }
}

function adapter(value: unknown): Adapter {
  if (value !== 'typed-flow' && value !== 'accessibility-first' && value !== 'playwright-mcp') {
    throw new Error('Unknown browser harness');
  }
  return value;
}

export async function handleAgentHarness(req: IncomingMessage, res: ServerResponse): Promise<void> {
  const stream = frames(req);
  res.setHeader('Content-Type', 'application/x-ndjson');
  res.setHeader('Cache-Control', 'no-store');
  let used = false;
  const exchange = async (command: Frame): Promise<unknown> => {
    if (used || res.destroyed) throw new Error('Only one task is allowed per tool');
    used = true;
    res.write(JSON.stringify(command) + '\n');
    const next = await stream.next();
    if (next.done || next.value.ok !== true) throw new Error('Task denied');
    return next.value.value;
  };
  try {
    const first = await stream.next();
    if (first.done) throw new Error('Expected a harness request');
    const { method, name, input, adapter: kind } = first.value;
    const { server } = await createBrokerHarness(
      {
        // The broker binds this connection. The adapter cannot select a session.
        sessionId: 'borrowed',
        transport: {
          runTask: (_id, task) => exchange({ task }),
          draftTrace: (_id, draft) => exchange({ draft }),
        },
      },
      adapter(kind)
    );
    try {
      const result =
        method === 'tools/list'
          ? await server.list()
          : method === 'tools/call' && typeof name === 'string'
            ? await server.call(name, input as Frame)
            : undefined;
      if (!result) throw new Error('Unsupported harness method');
      const payload = JSON.stringify({ result }) + '\n';
      if (Buffer.byteLength(payload) > MAX_FRAME) throw new Error('Oversized harness response');
      res.end(payload);
    } finally {
      await server.close();
    }
  } catch {
    if (!res.headersSent) res.statusCode = 400;
    if (!res.writableEnded) res.end('{"error":true}\n');
  } finally {
    req.resume();
  }
}
