/**
 * Frame Streaming Strategy Interface
 *
 * Defines the contract for different frame streaming implementations.
 * Currently supports CDP screencast (preferred) and polling (fallback).
 *
 * @module frame-streaming/strategies/interface
 */

import type { Page } from 'rebrowser-playwright';
import type { FrameWebSocket } from '../types';
import type { FrameSource } from '../frame';

/**
 * CDP-specific configuration options.
 *
 * CONTROL LEVERS for CDP screencast strategy:
 * - ackTimeoutMs: Responsiveness vs tolerance tradeoff
 * - maxAckFailures: Failure tolerance threshold
 * - frameLogInterval: Observability vs log noise
 * - pageCheckIntervalMs: Multi-tab responsiveness vs CPU
 */
export interface CdpStreamingConfig {
  /**
   * Timeout (ms) for acknowledging each screencast frame.
   * Chrome stops sending frames if ACKs are not received.
   * @default 1000
   */
  ackTimeoutMs: number;
  /**
   * Maximum consecutive ACK failures before logging an error.
   * @default 5
   */
  maxAckFailures: number;
  /**
   * Log frame statistics every N frames. 0 = disabled.
   * @default 60
   */
  frameLogInterval: number;
  /**
   * Interval (ms) for checking if the active page changed (multi-tab support).
   * @default 100
   */
  pageCheckIntervalMs: number;
}

/**
 * Default CDP configuration values.
 * Used when no explicit config is provided.
 */
export const DEFAULT_CDP_CONFIG: CdpStreamingConfig = {
  ackTimeoutMs: 1000,
  maxAckFailures: 5,
  frameLogInterval: 60,
  pageCheckIntervalMs: 100,
};

/**
 * Configuration for starting a streaming strategy.
 */
export interface StreamingStrategyConfig {
  /** Returns the current source only while this stream still owns its lease/page. */
  sourceForPage(page: Page): FrameSource | null;
  /** Session ID for logging and metrics */
  sessionId: string;
  /** Frame quality 1-100 */
  quality: number;
  /** Target FPS (primarily used by polling strategy) */
  targetFps: number;
  /** Screenshot scale */
  scale: 'css' | 'device';
  /** Whether to include performance timing headers */
  includePerfHeaders: boolean;
  /** Observe viewport changes made outside the WebSocket stream manager. */
  followViewport?: boolean;
  /** Discard buffered frames after the caller's document changes. */
  document?: () => { revision: number; url: string };
  /** Let an observer with its own recovery path replace a failed capture. */
  stopOnAckFailure?: boolean;
  /**
   * CDP-specific configuration (optional).
   * If not provided, DEFAULT_CDP_CONFIG is used.
   */
  cdp?: Partial<CdpStreamingConfig>;
}

/**
 * Callback to get WebSocket connection state.
 * Strategy implementations use this to check if WS is ready before sending frames.
 */
export interface WebSocketProvider {
  /** Get current WebSocket (may be null if not connected) */
  getWebSocket(): Pick<FrameWebSocket, 'readyState' | 'bufferedAmount' | 'send'> | null;
  /** Check if WebSocket is ready to send */
  isReady(): boolean;
}

/**
 * Callback to report frame statistics.
 */
export interface FrameStatsReporter {
  /** Report a successfully sent frame */
  onFrameSent(stats: FrameStats): void;
  /** Report a skipped frame */
  onFrameSkipped(reason: 'unchanged' | 'timeout' | 'ws_not_ready' | 'ws_backpressure'): void;
}

/**
 * Statistics for a single frame.
 */
export interface FrameStats {
  /** Capture time in ms */
  captureMs: number;
  /** Frame comparison time in ms (polling only) */
  compareMs?: number;
  /** WebSocket send time in ms */
  wsSendMs: number;
  /** Frame size in bytes */
  frameBytes: number;
}

/**
 * Handle returned when starting a streaming strategy.
 */
export interface StreamingHandle {
  /** Stop the streaming and cleanup resources */
  stop(): Promise<void>;
  /** Get total frames sent */
  getFrameCount(): number;
  /** Check if streaming is currently active */
  isActive(): boolean;
  /** Update quality setting (if supported) */
  updateQuality?(quality: number): void | Promise<void>;
  /** Update the effective delivery FPS limit */
  updateTargetFps?(fps: number): void;
  /** Change outgoing performance framing before acknowledging the update. */
  updatePerfMode?(enabled: boolean): void;
  /** Refresh capture after the command owner applies this Page's viewport. */
  updateViewport?(page: Page): Promise<void>;
}

/**
 * Provider function to get the current page.
 * Used for multi-tab support where the active page can change during streaming.
 */
export type PageProvider = () => Page;

/**
 * Interface for frame streaming strategies.
 *
 * Strategies handle the mechanics of capturing and sending frames.
 * The orchestrator handles WebSocket lifecycle and strategy selection.
 */
export interface FrameStreamingStrategy {
  /** Human-readable name for logging */
  readonly name: string;

  /**
   * Start streaming frames from the page.
   *
   * @param pageProvider - Function to get the current page (may change for multi-tab)
   * @param config - Streaming configuration
   * @param wsProvider - Provider for WebSocket connection
   * @param statsReporter - Reporter for frame statistics
   * @returns Handle to control and stop streaming
   */
  start(
    pageProvider: PageProvider,
    config: StreamingStrategyConfig,
    wsProvider: WebSocketProvider,
    statsReporter: FrameStatsReporter
  ): Promise<StreamingHandle>;

  /**
   * Check if this strategy is supported for the given page/browser.
   * CDP screencast requires Chrome/Chromium, polling works everywhere.
   */
  isSupported(page: Page): Promise<boolean>;
}
