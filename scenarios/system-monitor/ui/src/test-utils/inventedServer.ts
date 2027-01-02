import { readFile } from 'node:fs/promises';
import { createServer, type IncomingMessage } from 'node:http';
import type { AddressInfo } from 'node:net';
import path from 'node:path';
import { create, fromBinary, fromJson, ScalarType, toBinary, toJson, type DescField, type DescMessage, type DescMethodUnary, type DescService, type JsonValue, type Message } from '@bufbuild/protobuf';
import { reflect, type ReflectMessage } from '@bufbuild/protobuf/reflect';
import { AlertsService } from '@vrooli/proto-types/system-monitor/v1/alerts/alerts_pb';
import { CapacityService } from '@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb';
import { DeviceGraphService } from '@vrooli/proto-types/system-monitor/v1/devicegraph/devicegraph_pb';
import { InvestigationsService } from '@vrooli/proto-types/system-monitor/v1/investigations/investigations_pb';
import { MetricsService } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { ReportsService } from '@vrooli/proto-types/system-monitor/v1/reports/reports_pb';
import { ScriptsService } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';
import { SettingsService } from '@vrooli/proto-types/system-monitor/v1/settings/settings_pb';
import { TaskService } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { PairingService } from '@vrooli/proto-types/vrooli-bridge/v1/pairing/pairing_pb';

const SERVICES: DescService[] = [AlertsService, CapacityService, DeviceGraphService, InvestigationsService, MetricsService, PairingService, ReportsService, ScriptsService, SettingsService, TaskService];
const TYPES: Record<string, string> = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.json': 'application/json', '.wasm': 'application/wasm', '.woff2': 'font/woff2', '.png': 'image/png' };

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
/** Fresh enough to count as measured, and later for a later item. */
const lately = (item: number) => Date.now() - 4000 + item * 1000;

/** Fields whose invented value would say that something is wrong or absent. */
const QUIET = /error|reason|stale|truncated|partial|paused|failed|timed_out|resolved|acked|skip|cursor|unavailable|warning_text/;

/** A reading only counts in the unit that belongs to it. */
const unitOf = (reading: string): string => {
  if (/bandwidth/.test(reading)) return 'Mbps';
  if (/connections|count|faults/.test(reading)) return 'count';
  return 'percent';
};

function text(field: DescField, index: number, parent: string): string {
  const name = field.name;
  if (name === 'units') return unitOf(parent);
  if (name === 'status') return 'measured';
  if (QUIET.test(name)) return '';
  if (/(_at|time|timestamp|since|until|hour|start|end|_utc)$/.test(name)) return new Date(lately(index)).toISOString();
  if (name === 'severity') return 'warning';
  if (/mount/.test(name)) return index ? '/data' : '/';
  return `${name.replaceAll('_', ' ')} ${index + 1}`;
}

/** An answer with something in every field, so that a page draws all it can. */
function invent(message: ReflectMessage, item = 0, depth = 0, parent = ''): void {
  const one = (field: DescField, scalar: ScalarType | undefined, inner: DescMessage | undefined, index: number): unknown => {
    if (inner) {
      const value = reflect(inner);
      if (inner.typeName === 'google.protobuf.Timestamp') return reflect(inner, create(inner, { seconds: BigInt(Math.floor(lately(index) / 1000)) }));
      if (!inner.typeName.startsWith('google.protobuf.')) invent(value, index, depth + 1, field.name);
      return value;
    }
    switch (scalar) {
      case ScalarType.STRING: return text(field, index, parent);
      case ScalarType.BOOL: return !QUIET.test(field.name);
      case ScalarType.BYTES: return new Uint8Array();
      case ScalarType.INT64: case ScalarType.SINT64: case ScalarType.SFIXED64: case ScalarType.UINT64: case ScalarType.FIXED64: return BigInt(40 + index);
      default: return 40 + index;
    }
  };
  for (const field of message.fields) {
    if (field.oneof && field.oneof.fields[0] !== field) continue;
    if (field.fieldKind !== 'scalar' && depth > 5) continue;
    if (field.fieldKind === 'message') {
      if (!QUIET.test(field.name)) message.set(field, one(field, undefined, field.message, item));
    } else if (field.fieldKind === 'enum') message.set(field, field.enum.values.at(-1)?.number ?? 0);
    else if (field.fieldKind === 'scalar') message.set(field, one(field, field.scalar, undefined, item));
    else if (field.fieldKind === 'list' && !QUIET.test(field.name)) {
      const list = message.get(field);
      for (const index of [0, 1]) list.add(field.listKind === 'enum' ? field.enum.values[1]?.number : one(field, field.listKind === 'scalar' ? field.scalar : undefined, field.listKind === 'message' ? field.message : undefined, index));
    }
  }
}

const LOG = ['Volume /data is 96% full, 41 GB left', 'Backup skipped: not enough room on /data', 'nvme0n1: 41 GB free'];
const envelope = (data: unknown) => ({ available: true, generatedAt: ago(0), data });
const pstore = envelope({ path: '/sys/fs/pstore', entries: [{ name: 'dmesg-1', kind: 'dmesg', size: 2048, modified: ago(900) }] });
const boots = [{ index: 0, bootId: 'b0', firstEntry: ago(600), lastEntry: ago(0), clean: true }, { index: -1, bootId: 'b1', firstEntry: ago(9000), lastEntry: ago(700), clean: false, reason: 'No clean shutdown' }];
const mce = envelope({ window: '30d', uncorrected: 0, corrected: 1, rawSummary: 'one corrected' });

/** The calls that are not typed contracts. */
const PLAIN: [RegExp, () => unknown][] = [
  [/\/health$/, () => ({ status: 'healthy', processor_active: true, timestamp: ago(0) })],
  [/\/logs\/units$/, () => ({ available: true, units: ['disk.service', 'backup.service'], generatedAt: ago(0) })],
  [/\/logs\/boots$/, () => ({ available: true, boots, generatedAt: ago(0) })],
  [/\/logs$/, () => ({ available: true, generatedAt: ago(0), entries: LOG.map((message, index) => ({ timestamp: ago(index), realtime: index, unit: 'disk.service', priority: 3 + index, message, cursor: String(index), raw: JSON.stringify({ MESSAGE: message, PRIORITY: 3 + index }) })) })],
  [/\/forensics\/pstore$/, () => pstore],
  [/\/forensics\/boot-history$/, () => envelope({ boots })],
  [/\/forensics\/mce$/, () => mce],
  [/\/forensics\/summary$/, () => ({ generatedAt: ago(0), pstore, bootHistory: envelope({ boots }), mce, autoheal: { available: true, checks: [{ checkId: 'disk', status: 'ok', message: 'Enough room' }] } })],
  [/\/machines$/, () => [{ id: '', name: 'Studio PC', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' }]],
  [/\/machines\/connect$/, () => ({ bridge_available: true, enrollment_available: true, pending_requests: [], presets: [] })],
  [/\/auth\/hosted\/account$/, () => ({ status: 'disconnected' })],
  [/\/scenario-links$/, () => ({ url: '' })],
  [/\/metrics\/disk\/read-activity$/, () => {
    const rows = [{ pid: 41, name: 'backup', owner: 'studio', returned_bytes_per_second: 4096, storage_bytes_per_second: 2048, interval_seconds: 1 }];
    return { status: 'measured', platform: 'linux', semantics: 'Bytes that programs read', window_seconds: 1, rows, storage_rows: rows };
  }],
];

const bodyOf = async (request: IncomingMessage): Promise<Buffer> => {
  const parts: Buffer[] = [];
  for await (const part of request) parts.push(part as Buffer);
  return Buffer.concat(parts);
};

export interface Asked {
  path: string;
  message?: Message;
  idempotencyKey?: string;
}

/** Serves a built app over an invented computer. It remembers what was asked, and what it could not answer. */
export async function startInventedServer(directory: string) {
  const asked: Asked[] = [];
  const unknown = new Set<string>();
  const server = createServer((request, response) => {
    void (async () => {
      const url = new URL(request.url ?? '/', 'http://invented');
      const say = (status: number, type: string, body: string | Uint8Array) => { response.writeHead(status, { 'Content-Type': type }); response.end(body); };
      const received = await bodyOf(request);
      const key = request.headers['idempotency-key'];
      const entry: Asked = { path: url.pathname, ...(typeof key === 'string' ? { idempotencyKey: key } : {}) };
      const [, service, name] = /^\/(vrooli\.[\w.]+)\/(\w+)$/.exec(url.pathname) ?? [];
      const method = SERVICES.find(item => item.typeName === service)?.methods.find((item): item is DescMethodUnary => item.name === name);
      if (method) {
        const binary = request.headers['content-type'] === 'application/proto';
        entry.message = binary ? fromBinary(method.input, received) : fromJson(method.input, JSON.parse(received.toString() || '{}') as JsonValue, { ignoreUnknownFields: true });
        asked.push(entry);
        const answer = reflect(method.output);
        invent(answer);
        if (binary) say(200, 'application/proto', toBinary(method.output, answer.message));
        else say(200, 'application/json', JSON.stringify(toJson(method.output, answer.message)));
        return;
      }
      if (service?.startsWith('vrooli.compute_manager.')) {
        // Compute Manager with nothing in it. An empty answer is a whole one.
        const json = request.headers['content-type'] === 'application/json';
        say(200, json ? 'application/json' : 'application/proto', json ? '{}' : '');
        return;
      }
      const plain = PLAIN.find(([pattern]) => url.pathname.startsWith('/api/') && pattern.test(url.pathname))?.[1];
      if (plain) { asked.push(entry); say(200, 'application/json', JSON.stringify(plain())); return; }
      if (service || url.pathname.startsWith('/api/')) {
        unknown.add(url.pathname);
        say(404, 'application/json', JSON.stringify({ code: 'not_found', message: 'Not part of this invented computer' }));
        return;
      }
      if (url.pathname === '/paste') { say(200, 'text/html', '<!doctype html><title>Paste</title><link rel="icon" href="data:,"><textarea></textarea>'); return; }
      const file = path.extname(url.pathname) ? url.pathname : '/index.html';
      try {
        const content = await readFile(path.join(directory, path.normalize(file)));
        // The page server says where the app is mounted, for its own files.
        say(200, TYPES[path.extname(file)] ?? 'application/octet-stream', file === '/index.html' ? content.toString().replace('<head>', '<head><base href="/">') : content);
      }
      catch { unknown.add(url.pathname); say(404, 'text/plain', 'no such file'); }
    })().catch((error: unknown) => { unknown.add(`${request.url ?? ''}: ${String(error)}`); response.writeHead(500).end(); });
  });
  await new Promise<void>(resolve => { server.listen(0, '127.0.0.1', resolve); });
  return {
    port: (server.address() as AddressInfo).port,
    asked,
    unknown,
    stop: () => new Promise<void>(resolve => { server.close(() => { resolve(); }); server.closeAllConnections(); }),
  };
}
