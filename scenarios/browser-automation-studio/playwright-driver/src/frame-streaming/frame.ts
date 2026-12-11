import type { Page } from 'rebrowser-playwright';
import type { SessionState } from '../types/session';
import { activePageInputSource } from '../session/active-page';
import type { FrameWebSocket } from './types';
import { MAX_QUEUED_FRAME_BYTES } from './types';

/** The single owner for the bounded viewer-frame queue and its send side effect. */
export function sendQueuedFrame(
  socket: Pick<FrameWebSocket, 'bufferedAmount' | 'send'>,
  packet: Buffer,
  onBackpressure: () => void,
): boolean {
  if ((socket.bufferedAmount ?? 0) + packet.length > MAX_QUEUED_FRAME_BYTES) {
    onBackpressure();
    return false;
  }
  socket.send(packet);
  return true;
}

/** Captured before asynchronous work; never relabel bytes with a newer owner. */
export interface FrameSource {
  stream_kind: 'recording' | 'execution';
  session_id: string;
  execution_id: string;
  lease_id: string;
  page_id: string;
  input_source?: string;
}

export interface FrameViewport {
  width: number;
  height: number;
}

const MAX_VIEWPORT_SIDE = 16_384;

export function isFrameViewport(viewport: FrameViewport | null): viewport is FrameViewport {
  return viewport !== null
    && Number.isInteger(viewport.width) && viewport.width > 0 && viewport.width <= MAX_VIEWPORT_SIDE
    && Number.isInteger(viewport.height) && viewport.height > 0 && viewport.height <= MAX_VIEWPORT_SIDE;
}

export function sameFrameViewport(left: FrameViewport | null, right: FrameViewport | null): boolean {
  return left?.width === right?.width && left?.height === right?.height;
}

export type FrameSession = Pick<SessionState,
  'id' | 'ownerExecutionId' | 'leaseId' | 'leaseReleasedAt' | 'page' | 'pageBindings'>;

export function captureFrameSource(session: FrameSession, page: Page, streamKind: FrameSource['stream_kind']): FrameSource | null {
  const pageId = session.pageBindings.getId(page);
  if (session.page !== page || page.isClosed() || session.leaseReleasedAt ||
      !session.id || !session.ownerExecutionId || !session.leaseId || !pageId) return null;
  return {
    stream_kind: streamKind,
    session_id: session.id,
    execution_id: session.ownerExecutionId,
    lease_id: session.leaseId,
    page_id: pageId,
    ...(streamKind === 'recording' && { input_source: activePageInputSource(session) }),
  };
}

export function sameFrameSource(left: FrameSource | null, right: FrameSource): boolean {
  return left?.stream_kind === right.stream_kind && left.session_id === right.session_id && left.execution_id === right.execution_id &&
    left.lease_id === right.lease_id && left.page_id === right.page_id && left.input_source === right.input_source;
}

/** One source-bearing wire format, independent of optional performance mode. */
export function encodeFrame(
  source: FrameSource,
  jpeg: Buffer,
  capturedAt: number,
  timing?: Record<string, string | number | boolean>,
  viewport?: FrameViewport | null,
  pageURL?: string,
): Buffer {
  const header = Buffer.from(JSON.stringify({
    version: 1,
    source,
    captured_at: new Date(capturedAt).toISOString(),
    timing,
    page_url: pageURL,
    ...(source.stream_kind === 'recording' && viewport && {
      viewport_width: viewport.width,
      viewport_height: viewport.height,
    }),
  }));
  const length = Buffer.alloc(4);
  length.writeUInt32BE(header.length,0);
  return Buffer.concat([length,header,jpeg]);
}
