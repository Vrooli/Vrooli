/**
 * Vision Model Client Types
 *
 * STABILITY: STABLE CONTRACT
 *
 * This module defines the interface for vision model clients.
 * The production implementation is the AI Gateway client; tests provide local
 * fakes at the client boundary.
 *
 * TESTING SEAM: Mock this interface for unit tests to avoid real LLM calls.
 */

import type { BrowserAction } from '../action/types';

/**
 * Interface for vision model clients.
 * Testing seam: Mock this interface for unit tests.
 */
export interface VisionModelClient {
  /**
   * Analyze a screenshot and determine the next browser action.
   */
  analyze(request: VisionAnalysisRequest): Promise<VisionAnalysisResponse>;

  /** Get provider-neutral route metadata for diagnostics and UI. */
  getModelSpec(): VisionModelSpec;
}

/**
 * Request for vision model analysis.
 */
export interface VisionAnalysisRequest {
  /** Raw screenshot (PNG/JPEG), omitted for accessibility-only inference. */
  screenshot?: Buffer;

  /** Screenshot with numbered element labels (optional optimization) */
  annotatedScreenshot?: Buffer;

  /** Element metadata for label-based selection */
  elementLabels?: ElementLabel[];

  /** User's goal (e.g., "Order chicken from the menu") */
  goal: string;

  /** Conversation history for multi-step reasoning */
  conversationHistory: ConversationMessage[];

  /** Current URL for context */
  currentUrl: string;

  /** Stable per-inference operation identity derived from the caller root. */
  operationId: string;
  /** Whether earlier screenshot-bearing turns may be included with this call. */
  includeHistoryImages?: boolean;
}

/**
 * Response from vision model analysis.
 */
export interface VisionAnalysisResponse {
  /** The action to perform */
  action: BrowserAction;

  /** Model's reasoning (for UI display) */
  reasoning: string;

  /** Whether the goal has been achieved */
  goalAchieved: boolean;

  /** Confidence score (0-1) */
  confidence: number;

  /** Token usage for credit calculation */
  tokensUsed: TokenUsage;

  /** Gateway-resolved inference and accounting fields retained for the run receipt. */
  inferenceReceipt?: InferenceReceipt;

  /** Raw response for debugging */
  rawResponse?: string;
}

export interface InferenceReceipt {
  rootOperationId: string;
  billingOperationId?: string;
  source: 'local' | 'own-key' | 'vrooli-credits';
  providerCallsMade?: number;
  provider?: string;
  model?: string;
  inputTokens: number;
  outputTokens: number;
  inputTokensProvenance?: string;
  outputTokensProvenance?: string;
  costMicros?: number | string;
  costProvenance?: string;
  creditsCharged?: number | string;
  accountingStatus?: string;
  applied?: {
    temperatureSent?: number;
    temperatureSupport?: string;
    maxOutputTokensEffective?: number;
    maxOutputTokensSource?: string;
  };
}

/**
 * Token usage for credit calculation.
 */
export interface TokenUsage {
  promptTokens: number;
  completionTokens: number;
  totalTokens: number;
}

/**
 * Provider-neutral route specification.
 */
export interface VisionModelSpec {
  /** Internal identifier */
  id: string;
  /** UI display name */
  displayName: string;
  /** Owning execution boundary. */
  provider: 'ai-gateway' | 'mock';
  /** Optional provider metadata retained for alternate test/consumer clients. */
  apiModelId?: string;
  /** Optional provider metadata retained for alternate test/consumer clients. */
  maxContextTokens?: number;
  /** Whether this client exposes native computer-use tools. */
  supportsComputerUse: boolean;
  /** Can use numbered labels */
  supportsElementLabels: boolean;
  /** Show in recommended list. */
  recommended: boolean;
  /** Route tier is intentionally not a price tier. */
  tier: 'local' | 'remote' | 'mock' | 'exception';
}

/** Provider-neutral routing profiles understood by AI Gateway. */
export type GatewayProfile = 'local_first' | 'remote_only';

/**
 * Element label for annotated screenshots.
 */
export interface ElementLabel {
  /** Label number shown on screenshot */
  id: number;
  /** CSS selector for the element */
  selector: string;
  /** Element tag name */
  tagName: string;
  /** Bounding box */
  bounds: {
    x: number;
    y: number;
    width: number;
    height: number;
  };
  /** Text content (truncated) */
  text?: string;
  /** Role/type of element */
  role?: string;
  /** Placeholder text */
  placeholder?: string;
  /** Aria label */
  ariaLabel?: string;
}

/**
 * Conversation message for multi-step reasoning.
 */
export interface ConversationMessage {
  role: 'user' | 'assistant' | 'system';
  content: string;
  /** Screenshot for this message (if applicable) */
  screenshot?: Buffer;
}

/**
 * Error thrown by vision model clients.
 */
export class VisionModelError extends Error {
  constructor(
    message: string,
    public readonly code: VisionErrorCode,
    public readonly retryable: boolean = false,
    public readonly cause?: Error
  ) {
    super(message);
    this.name = 'VisionModelError';
  }
}

/**
 * Vision model error codes.
 */
export type VisionErrorCode =
  | 'RATE_LIMITED'
  | 'QUOTA_EXCEEDED'
  | 'INVALID_API_KEY'
  | 'MODEL_UNAVAILABLE'
  | 'CONTEXT_TOO_LONG'
  | 'PARSE_ERROR'
  | 'NETWORK_ERROR'
  | 'OUTCOME_UNCERTAIN'
  | 'NO_ELIGIBLE_ROUTE'
  | 'UNKNOWN';
