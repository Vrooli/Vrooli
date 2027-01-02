/**
 * Handler Base Types and Utilities
 *
 * STABILITY: STABLE CORE
 *
 * This module defines the foundational interfaces for all instruction handlers.
 * Changes here affect ALL handlers and should be made with care.
 *
 * - HandlerContext: Stable - only additive changes
 * - HandlerResult: Re-exported from outcome-builder (stable)
 * - InstructionHandler: Stable - contract for all handlers
 * - BaseHandler: Stable - shared utilities
 *
 * To add a new instruction type, create a new handler file in handlers/
 * that implements InstructionHandler. Do NOT modify this file.
 */

import type { Page, BrowserContext, Frame, Locator } from 'playwright-core';
import { InvalidInstructionError } from '../utils/errors';
import type { Config } from '../config';
import type { Logger } from '../utils/logger';
import type { AppTargetSpec, BrowserPermissionProfile } from '../types/session';
import type { InteractionState } from '../session/interaction-state';

// Import types from proto and outcome-builder
import type { HandlerInstruction } from '../proto';
import type {
  HandlerResult,
  Screenshot,
  DOMSnapshot,
  ConsoleLogEntry,
  NetworkEvent,
} from '../outcome/outcome-builder';

// Re-export for handler use
export type { HandlerResult, Screenshot, DOMSnapshot, ConsoleLogEntry, NetworkEvent };

// HandlerInstruction is the primary instruction type for handlers
export type { HandlerInstruction };

/**
 * CompiledInstruction is an alias for HandlerInstruction.
 * Handlers use this type for instruction parameters.
 */
export type CompiledInstruction = HandlerInstruction;

/**
 * Handler execution context
 *
 * Provides all necessary context for handler execution.
 * This is the UNIFIED context type used across the execution pipeline.
 * Both handlers and the instruction executor use this same type.
 *
 * SEAM: Unified Execution Context
 * This interface defines the contract between the execution layer and handlers.
 * Adding new context fields should be done here, not in individual handlers.
 *
 * ┌─────────────────────────────────────────────────────────────────────────┐
 * │ FIELD LIFECYCLE:                                                        │
 * │                                                                         │
 * │   REQUIRED (always populated):                                          │
 * │     page, browserContext, config, logger, sessionId                     │
 * │                                                                         │
 * │   OPTIONAL (populated when relevant):                                   │
 * │     tabStack - when multi-tab operations are used                       │
 * │     frameStack - when frame navigation is used                          │
 * │                                                                         │
 * │   OUTPUT (handlers may populate):                                       │
 * │     screenshot, domSnapshot, consoleLogs, networkEvents                 │
 * └─────────────────────────────────────────────────────────────────────────┘
 *
 * NOTE: Uses `browserContext` (not `context`) to avoid confusion with
 * the overloaded term "context" in other parts of the codebase.
 */
export interface HandlerContext {
  // -------------------------------------------------------------------------
  // REQUIRED FIELDS - Always populated by execution layer
  // -------------------------------------------------------------------------

  /** The main Playwright page for browser interaction */
  page: Page;
  /** Strict, page-bound target for the current semantic action only. */
  actionTarget?: Locator;
  /** Only for a shared browser turn. The driver owns both checks. */
  workspace?: { signal: AbortSignal; allowed: () => boolean };
  /** The Playwright browser context (for cookies, permissions, storage) */
  browserContext: BrowserContext;
  /** Application configuration */
  config: Config;
  /** Scoped logger instance */
  logger: Logger;
  /** Session identifier for logging and tracking */
  sessionId: string;
  /** Trusted permission subset copied from the admitted session lease. */
  permissionProfile?: BrowserPermissionProfile;
  /** One revocable rule set, shared across instructions on this execution lease. */
  networkMocks?: import('../session/network-mocks').NetworkMocks;
  /** The admitted target identity, when this is a controlled Electron run. */
  electronTarget?: AppTargetSpec;
  /** Semantic interaction state requested by a validation capture, if any. */
  interactionState?: InteractionState;

  // -------------------------------------------------------------------------
  // OPTIONAL FIELDS - Populated when relevant features are used
  // -------------------------------------------------------------------------

  /**
   * Multi-tab support - stack of open pages.
   * Populated when new-tab instruction opens additional tabs.
   * The current page is always at the top of the stack.
   */
  tabStack?: Page[];

  /**
   * Frame navigation support - stack of frame hierarchy.
   * Populated when enter-frame instruction navigates into iframes.
   * Used to track frame depth for exit-frame operations.
   */
  frameStack?: Frame[];

  // -------------------------------------------------------------------------
  // OUTPUT FIELDS - Handlers may populate for telemetry
  // -------------------------------------------------------------------------

  /**
   * Screenshot captured during handler execution.
   * If populated, the orchestrator will use this instead of capturing.
   */
  screenshot?: Screenshot;
  /** DOM snapshot captured during handler execution */
  domSnapshot?: DOMSnapshot;
  /** Console log entries observed during execution */
  consoleLogs?: ConsoleLogEntry[];
  /** Network events observed during execution */
  networkEvents?: NetworkEvent[];
}

/** A selected document owns DOM operations; Page still owns physical input and capture. */
export type BrowserDocument = Page | Frame;

export function getDocument(context: Pick<HandlerContext, 'page' | 'frameStack'>): BrowserDocument {
  const frames = context.frameStack;
  if (!frames?.length) return context.page;
  let parent = context.page.mainFrame();
  for (const frame of frames) {
    if (frame.isDetached() || frame.page() !== context.page || frame.parentFrame() !== parent) {
      throw new InvalidInstructionError('Selected frame is detached or belongs to another document; select a frame again');
    }
    parent = frame;
  }
  return parent;
}

/**
 * Base handler interface
 *
 * All instruction handlers must implement this interface
 */
export interface InstructionHandler {
  /**
   * Get instruction types this handler supports
   */
  getSupportedTypes(): string[];

  /**
   * Execute instruction
   */
  execute(instruction: CompiledInstruction, context: HandlerContext): Promise<HandlerResult>;
}

/**
 * Base handler implementation with common utilities
 *
 * Handlers are responsible for executing browser automation instructions.
 * Outcome building is delegated to domain/outcome-builder.ts - handlers
 * return HandlerResult which is transformed by the route layer.
 */
export abstract class BaseHandler implements InstructionHandler {
  abstract getSupportedTypes(): string[];
  abstract execute(
    instruction: CompiledInstruction,
    context: HandlerContext
  ): Promise<HandlerResult>;

  /**
   * Wait for element with timeout
   */
  protected async waitForElement(page: Page, selector: string, timeoutMs?: number): Promise<void> {
    await page.waitForSelector(selector, {
      timeout: timeoutMs,
      state: 'visible',
    });
  }

  /**
   * Get element bounding box
   */
  protected async getBoundingBox(
    page: Page,
    selector: string
  ): Promise<{ x: number; y: number; width: number; height: number } | null> {
    const element = page.locator(selector).first();
    const box = await element.boundingBox();

    if (!box) {
      return null;
    }

    return {
      x: box.x,
      y: box.y,
      width: box.width,
      height: box.height,
    };
  }

  /**
   * Extract text from page
   */
  protected async extractText(page: Page, selector?: string): Promise<string> {
    if (selector) {
      const element = page.locator(selector).first();
      const text = await element.textContent();
      return text || '';
    }

    const bodyText = await page.textContent('body');
    return bodyText || '';
  }

  /**
   * Extract attribute from element
   */
  protected async extractAttribute(
    page: Page,
    selector: string,
    attribute: string
  ): Promise<string | null> {
    const element = page.locator(selector).first();
    return element.getAttribute(attribute);
  }

  /**
   * Require typed params from instruction.action.
   * Throws an error if the instruction doesn't have a typed action - this indicates
   * an execution path that hasn't been migrated to populate the Action field.
   */
  protected requireTypedParams<T>(params: T | undefined, handlerType: string, nodeId: string): T {
    if (!params) {
      throw new Error(
        `[${handlerType}] Missing typed action params for node ${nodeId}. ` +
          `This indicates an unmigrated execution path - all instructions should have action populated.`
      );
    }
    return params;
  }

  /**
   * Create a missing required parameter error result.
   */
  protected missingParamError(handlerType: string, paramName: string): HandlerResult {
    return {
      success: false,
      error: {
        message: `${handlerType} instruction missing ${paramName} parameter`,
        code: 'MISSING_PARAM',
        kind: 'orchestration',
        retryable: false,
      },
    };
  }
}
