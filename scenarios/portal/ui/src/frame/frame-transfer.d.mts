/**
 * Type declarations for the plain-JavaScript frame photo transport.
 *
 * The runtime (`frame-transfer.mjs`) stays dependency-free JS so it can load in
 * a frame ServiceWorker context; these declarations give the TypeScript tests
 * real signatures instead of implicit `any`.
 */

export interface FramePhotoFile {
  name: string;
  type?: string;
  size?: number;
  arrayBuffer: () => Promise<ArrayBuffer>;
}

export interface FramePhoto {
  name: string;
  type?: string;
  size?: number;
  blob: Blob;
}

export interface FrameTransferStatus {
  state?: string;
  id?: string;
  name?: string;
  size?: number;
  reason?: string;
}

export interface FramePhotoSenderOptions {
  signal?: AbortSignal;
  onProgress?: (progress: { sent: number; total: number }) => void;
}

export interface FramePhotoReceiverOptions {
  approve: (photo: { name: string; type?: string; size?: number }) => boolean | Promise<boolean>;
  onPhoto: (photo: FramePhoto) => void | Promise<void>;
  onStatus?: (status: FrameTransferStatus) => void;
  now?: () => number;
}

export interface FramePhotoReceiverEndpoint {
  close(): void;
}

export function sendFramePhotos(
  channel: unknown,
  files: ReadonlyArray<FramePhotoFile>,
  options?: FramePhotoSenderOptions,
): Promise<void>;

export function installFramePhotoReceiver(
  channel: unknown,
  options: FramePhotoReceiverOptions,
): FramePhotoReceiverEndpoint;
