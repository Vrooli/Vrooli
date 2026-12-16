/**
 * Shared error display component for pipeline operations.
 * Provides consistent error UI with copy and retry functionality.
 */

import { useCallback, useMemo } from "react";
import { XCircle, Copy, RefreshCw, Lightbulb } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { writeToClipboard } from "../../lib/browser";
import { getRecoverySuggestions } from "../../services/pipeline.service";
import type { PipelineErrorInfo } from "../../store/pipelineTypes";

interface PipelineErrorDisplayProps {
  title?: string;
  errorMessage: string;
  suggestion?: string | null;
  onRetry?: () => void;
  onCopy?: () => void;
  className?: string;
}

interface PipelineErrorRecoveryProps {
  /** Structured error info from pipeline store */
  errorInfo: PipelineErrorInfo;
  /** Callback when retry button is clicked */
  onRetry?: () => void;
  /** Callback when dismiss button is clicked */
  onDismiss?: () => void;
  /** Additional CSS class */
  className?: string;
}

/**
 * Displays pipeline errors with copy and retry functionality.
 */
export function PipelineErrorDisplay({
  title = "Operation failed",
  errorMessage,
  suggestion,
  onRetry,
  onCopy,
  className = "",
}: PipelineErrorDisplayProps) {
  const handleCopy = useCallback(async () => {
    await writeToClipboard(errorMessage);
    onCopy?.();
  }, [errorMessage, onCopy]);

  return (
    <div
      className={`space-y-2 rounded-lg border border-[color:var(--color-danger-red-900)] bg-[color:var(--color-danger-red-950)]/20 p-3 text-xs text-[color:var(--color-danger-red-200)] ${className}`}
    >
      <div className="flex items-center gap-2 text-[color:var(--color-danger-red-300)]">
        <XCircle className="h-3 w-3" />
        <span>{title}</span>
      </div>
      <pre className="max-h-32 overflow-y-auto whitespace-pre-wrap font-mono text-[11px] text-[color:var(--color-danger-red-200)]/80">
        {errorMessage}
      </pre>
      {suggestion && <p className="text-[color:var(--color-warning-yellow-200)]">{suggestion}</p>}
      <div className="flex gap-2">
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            void handleCopy();
          }}
          className="gap-1"
         shape="square">
          <Copy className="h-3 w-3" />
          Copy error
        </Button>
        {onRetry && (
          <Button variant="outline" size="sm" onClick={onRetry} shape="square">
            Retry
          </Button>
        )}
      </div>
    </div>
  );
}

/**
 * Compact inline error for smaller spaces.
 */
export function InlineError({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <div className="flex items-center gap-2">
      <div className="flex items-center gap-1 text-app-danger">
        <XCircle className="h-4 w-4" />
        <span className="text-sm">{message}</span>
      </div>
      {onRetry && (
        <Button variant="outline" size="sm" onClick={onRetry} shape="square">
          Retry
        </Button>
      )}
    </div>
  );
}

/**
 * Enhanced error recovery component that uses categorized suggestions.
 * Wires the getRecoverySuggestions service function to the UI.
 */
export function PipelineErrorRecovery({
  errorInfo,
  onRetry,
  onDismiss,
  className = "",
}: PipelineErrorRecoveryProps) {
  // Get recovery suggestions - prefer from errorInfo, fall back to category-based
  const suggestions = useMemo(() => {
    // If errorInfo already has suggestions, use them
    if (errorInfo.suggestions && errorInfo.suggestions.length > 0) {
      return errorInfo.suggestions;
    }
    // Otherwise, get suggestions based on category
    if (errorInfo.category) {
      return getRecoverySuggestions(errorInfo.category);
    }
    return [];
  }, [errorInfo.suggestions, errorInfo.category]);

  const handleCopy = useCallback(async () => {
    const detailText = errorInfo.details
      ? `\nDetails:\n${JSON.stringify(errorInfo.details, null, 2)}`
      : "";
    const fullMessage = `Error: ${errorInfo.message}\nCategory: ${errorInfo.category ?? "unknown"}\nSuggestions:\n${suggestions.map((s) => `- ${s}`).join("\n")}${detailText}`;
    await writeToClipboard(fullMessage);
  }, [errorInfo, suggestions]);

  return (
    <div
      className={`space-y-3 rounded-lg border border-[color:var(--color-danger-red-900)] bg-[color:var(--color-danger-red-950)]/30 p-4 ${className}`}
    >
      {/* Error header */}
      <div className="flex items-start gap-3">
        <XCircle className="mt-0.5 h-5 w-5 flex-shrink-0 text-app-danger" />
        <div className="flex-1 space-y-1">
          <p className="font-medium text-[color:var(--color-danger-red-200)]">{errorInfo.message}</p>
          {errorInfo.category && (
            <p className="text-xs text-[color:var(--color-danger-red-300)]/60">
              Error category: {errorInfo.category}
            </p>
          )}
        </div>
      </div>

      {/* Recovery suggestions */}
      {suggestions.length > 0 && (
        <div className="space-y-2 rounded-md bg-[color:var(--color-warning-amber-950)]/30 p-3">
          <div className="flex items-center gap-2 text-[color:var(--color-warning-amber-200)]">
            <Lightbulb className="h-4 w-4" />
            <span className="text-sm font-medium">Suggested actions</span>
          </div>
          <ul className="space-y-1 pl-6 text-sm text-[color:var(--color-warning-amber-100)]/80">
            {suggestions.map((suggestion, index) => (
              <li key={index} className="list-disc">
                {suggestion}
              </li>
            ))}
          </ul>
        </div>
      )}

      {/* Action buttons */}
      <div className="flex gap-2 pt-1">
        {onRetry && (
          <Button
            variant="outline"
            size="sm"
            onClick={onRetry}
            className="gap-1.5 border-[color:var(--color-danger-red-700)] text-[color:var(--color-danger-red-200)] hover:bg-[color:var(--color-danger-red-900)]/30"
           shape="square">
            <RefreshCw className="h-3 w-3" />
            Retry
          </Button>
        )}
        <Button
          variant="ghost"
          size="sm"
          onClick={() => {
            void handleCopy();
          }}
          className="gap-1.5 text-[color:var(--color-danger-red-300)]/70 hover:text-[color:var(--color-danger-red-200)]"
         shape="square">
          <Copy className="h-3 w-3" />
          Copy details
        </Button>
        {onDismiss && (
          <Button
            variant="ghost"
            size="sm"
            onClick={onDismiss}
            className="ml-auto text-[color:var(--color-danger-red-300)]/70 hover:text-[color:var(--color-danger-red-200)]"
           shape="square">
            Dismiss
          </Button>
        )}
      </div>
    </div>
  );
}
