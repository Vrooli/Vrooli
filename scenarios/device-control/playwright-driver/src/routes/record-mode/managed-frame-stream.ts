import type { IncomingMessage, ServerResponse } from 'http';
import type { Frame as BrowserFrame, Page } from 'playwright-core';
import type { Config } from '../../config';
import { instrumentFrames } from '../../frame-streaming/stats';
import { captureFrameSource } from '../../frame-streaming/frame';
import { CdpScreencastStrategy } from '../../frame-streaming/strategies/cdp-screencast';
import type { CdpStreamingConfig, StreamingHandle } from '../../frame-streaming/strategies/interface';
import { sendJson } from '../../middleware';
import type { SessionManager } from '../../session/manager';
import { isWorkspaceTarget } from '../../session/workspace-scope';
import { SESSION_EXECUTION_HEADER, SESSION_LEASE_HEADER } from '../session-lease';
import { recordingOwner, recordingPermissionDenied, sendRecordingError } from './recording-ownership';

const contentType = 'application/octet-stream';
const heartbeat = Buffer.alloc(4);
const maxViewers = 8;
const capture = new CdpScreencastStrategy();
const streams = new Map<string, ManagedFrameStream>();

type Frame = { data: Buffer; document: string };

class ManagedFrameStream {
  private readonly viewers = new Map<ServerResponse, Frame | undefined>();
  private readonly capture: Promise<StreamingHandle>;
  private readonly monitor: ReturnType<typeof setInterval>;
  private latest?: Frame;
  private handle?: StreamingHandle;
  private documentRevision = 0;
  private closed?: Promise<void>;
  private readonly onNavigation = (frame: BrowserFrame) => {
    if (frame === this.page.mainFrame()) this.documentRevision++;
  };
  private readonly onPageClose = () => this.close();

  constructor(
    private readonly sessionId: string,
    private readonly page: Page,
    private readonly source: () => ReturnType<typeof captureFrameSource>,
    cdp: CdpStreamingConfig,
  ) {
    const socket = { readyState: 1, send: (data: Buffer) => this.publish(data) };
    page.on('framenavigated', this.onNavigation);
    page.once('close', this.onPageClose);
    this.capture = capture.start(() => page, {
      sessionId,
      sourceForPage: source,
      quality: 65,
      targetFps: 30,
      scale: 'css',
      includePerfHeaders: false,
      followViewport: true,
      document: () => {
        const url = page.url();
        return { revision: this.documentRevision, url: Buffer.byteLength(url) <= 2048 ? url : '' };
      },
      stopOnAckFailure: true,
      cdp,
    }, {
      getWebSocket: () => this.closed ? null : socket,
      isReady: () => !this.closed,
    }, instrumentFrames(capture));
    void this.capture.then(
      handle => { this.handle = handle; },
      () => this.close(),
    );
    this.monitor = setInterval(() => {
      if (!this.source() || this.handle?.isActive() === false) {
        this.close();
        return;
      }
      for (const res of this.viewers.keys()) {
        if (!res.writableNeedDrain) res.write(heartbeat);
      }
    }, 5_000);
  }

  subscribe(res: ServerResponse): boolean {
    if (this.closed || this.viewers.size >= maxViewers) return false;
    res.once('close', () => {
      this.viewers.delete(res);
      if (this.viewers.size === 0) this.close();
    });
    res.on('drain', () => {
      const pending = this.viewers.get(res);
      if (!pending || this.closed) return;
      this.viewers.set(res, undefined);
      if (this.source() && pending.document === this.document()) res.write(pending.data);
    });
    this.viewers.set(res, undefined);
    res.writeHead(200, { 'Content-Type': contentType, 'Cache-Control': 'no-store, no-transform' });
    res.flushHeaders();
    if (this.source() && this.latest?.document === this.document()) res.write(this.latest.data);
    return true;
  }

  stopping(): Promise<void> | undefined {
    return this.closed;
  }

  private document(): string {
    const viewport = this.page.viewportSize();
    return JSON.stringify([this.documentRevision, viewport?.width, viewport?.height]);
  }

  private publish(data: Buffer): void {
    const headerLength = data.readUInt32BE(0);
    if (data.length - 4 - headerLength > 8 * 1024 * 1024) return;
    const header = JSON.parse(data.toString('utf8', 4, 4 + headerLength)) as { viewport_width?: number };
    if (!header.viewport_width) return;
    const packet = Buffer.allocUnsafe(data.length + 4);
    packet.writeUInt32BE(data.length, 0);
    data.copy(packet, 4);
    const latest = { data: packet, document: this.document() };
    this.latest = latest;
    for (const res of this.viewers.keys()) {
      if (res.writableNeedDrain) this.viewers.set(res, latest);
      else res.write(latest.data);
    }
  }

  private close(): void {
    if (this.closed) return;
    this.closed = this.capture.then(handle => handle.stop(), () => {}).catch(() => {}).finally(() => {
      streams.delete(this.sessionId);
    });
    clearInterval(this.monitor);
    this.page.off('framenavigated', this.onNavigation);
    this.page.off('close', this.onPageClose);
    this.latest = undefined;
    for (const res of this.viewers.keys()) res.end();
    this.viewers.clear();
  }
}

export async function handleManagedFrameStream(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  manager: SessionManager,
  config: Config['frameStreaming'],
): Promise<void> {
  try {
    const owned = recordingOwner({
      execution_id: req.headers[SESSION_EXECUTION_HEADER],
      lease_id: req.headers[SESSION_LEASE_HEADER],
    }, sessionId, manager);
    const session = owned();
    if (!isWorkspaceTarget(session)) {
      sendJson(res, 404, { error: 'managed browser session not found' });
      return;
    }
    const denied = recordingPermissionDenied(session, 'screenshot');
    if (denied) throw new Error('BROWSER_PERMISSION_DENIED: ' + denied);
    const page = session.page;
    const source = () => {
      try {
        const current = owned();
        if (!recordingPermissionDenied(current, 'screenshot')) return captureFrameSource(current, page, 'recording');
      } catch {
        // A released lease or replaced session cannot publish more frames.
      }
      return null;
    };
    if (!config.useScreencast || !source() || !(await capture.isSupported(page)) || session.spec.frame_scale === 'device') {
      sendJson(res, 503, { error: 'managed browser frame streaming unavailable' });
      return;
    }
    const stopping = streams.get(sessionId)?.stopping();
    if (stopping) await stopping;
    if (res.destroyed) return;
    if (!source()) {
      sendJson(res, 503, { error: 'managed browser frame streaming unavailable' });
      return;
    }
    let stream = streams.get(sessionId);
    if (!stream) {
      stream = new ManagedFrameStream(sessionId, page, source, config.cdp);
      streams.set(sessionId, stream);
    }
    if (!stream.subscribe(res)) sendJson(res, 503, { error: 'managed browser frame streaming unavailable' });
  } catch (error) {
    if (res.headersSent) res.destroy();
    else sendRecordingError(res, error as Error, '/session/:id/record/frame-stream');
  }
}
