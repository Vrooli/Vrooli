import { useState } from 'react';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import type { ReplayPreviewResponse } from '../types/types';
import type { ErrorDetails } from './RecordModeBanners';

/** Modal showing full error details with copy functionality */
export function ErrorDetailsModal({
  open,
  error,
  onClose,
}: {
  open: boolean;
  error: ErrorDetails | null;
  onClose: () => void;
}) {
  const [copied, setCopied] = useState(false);
  const [showStackTrace, setShowStackTrace] = useState(false);

  if (!open || !error) return null;

  const formatTimestamp = (date: Date) => {
    return date.toISOString();
  };

  const getSourceLabel = (source: ErrorDetails['source']) => {
    const labels: Record<ErrorDetails['source'], string> = {
      session: 'Session Management',
      frame: 'Frame Streaming',
      recording: 'Recording Engine',
      api: 'API Request',
      unknown: 'Unknown',
    };
    return labels[source] ?? 'Unknown';
  };

  const buildErrorJson = () => {
    const errorData: Record<string, unknown> = {
      message: error.message,
      timestamp: formatTimestamp(error.timestamp),
      source: error.source,
    };

    if (error.code) errorData.code = error.code;
    if (error.sessionId) errorData.sessionId = error.sessionId;
    if (error.url) errorData.url = error.url;
    if (error.stackTrace) errorData.stackTrace = error.stackTrace;
    if (error.rawError !== undefined) {
      try {
        errorData.rawError = typeof error.rawError === 'string'
          ? error.rawError
          : JSON.parse(JSON.stringify(error.rawError));
      } catch {
        errorData.rawError = String(error.rawError);
      }
    }

    return JSON.stringify(errorData, null, 2);
  };

  const handleCopyAll = async () => {
    try {
      await navigator.clipboard.writeText(buildErrorJson());
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      console.error('Failed to copy error details:', err);
    }
  };

  return (
    <ResponsiveDialog open title="Error Details" onClose={onClose} closeLabel="Close error details" size="md" contentPadding="none">

        {/* Content */}
        <div className="flex-1 overflow-y-auto px-6 py-4 space-y-4">
          {/* Error Message */}
          <div>
            <label className="block text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider mb-1">
              Error Message
            </label>
            <div className="p-3 bg-[color:var(--color-danger-red-50)] dark:bg-[color:var(--color-danger-red-900)]/20 rounded-lg border border-[color:var(--color-danger-red-200)] dark:border-[color:var(--color-danger-red-800)]">
              <p className="text-sm text-[color:var(--color-danger-red-800)] dark:text-[color:var(--color-danger-red-200)] break-words">{error.message}</p>
            </div>
          </div>

          {/* Metadata Grid */}
          <div className="grid grid-cols-2 gap-4">
            <div>
              <label className="block text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider mb-1">
                Timestamp
              </label>
              <p className="text-sm font-mono text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)]">
                {formatTimestamp(error.timestamp)}
              </p>
            </div>
            <div>
              <label className="block text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider mb-1">
                Source
              </label>
              <span className="inline-flex items-center px-2 py-0.5 text-xs font-medium rounded bg-[color:var(--color-neutral-gray-100)] dark:bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
                {getSourceLabel(error.source)}
              </span>
            </div>
            {error.code && (
              <div>
                <label className="block text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider mb-1">
                  Error Code
                </label>
                <span className="inline-flex items-center px-2 py-0.5 text-xs font-mono rounded bg-[color:var(--color-danger-red-100)] dark:bg-[color:var(--color-danger-red-900)]/30 text-[color:var(--color-danger-red-700)] dark:text-[color:var(--color-danger-red-300)]">
                  {error.code}
                </span>
              </div>
            )}
            {error.sessionId && (
              <div>
                <label className="block text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider mb-1">
                  Session ID
                </label>
                <p className="text-sm font-mono text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] truncate" title={error.sessionId}>
                  {error.sessionId}
                </p>
              </div>
            )}
          </div>

          {/* URL if present */}
          {error.url && (
            <div>
              <label className="block text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider mb-1">
                URL
              </label>
              <p className="text-sm font-mono text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] break-all">{error.url}</p>
            </div>
          )}

          {/* Stack Trace (collapsible) */}
          {error.stackTrace && (
            <div>
              <button
                onClick={() => setShowStackTrace(!showStackTrace)}
                className="flex items-center gap-2 text-xs font-medium text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] uppercase tracking-wider hover:text-[color:var(--color-neutral-gray-700)] dark:hover:text-[color:var(--color-neutral-gray-200)] transition-colors"
              >
                <svg
                  className={`w-4 h-4 transition-transform ${showStackTrace ? 'rotate-90' : ''}`}
                  fill="none"
                  stroke="currentColor"
                  viewBox="0 0 24 24"
                >
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5l7 7-7 7" />
                </svg>
                Stack Trace
              </button>
              {showStackTrace && (
                <pre className="mt-2 p-3 bg-[color:var(--color-neutral-gray-900)] rounded-lg text-xs text-[color:var(--color-neutral-gray-300)] overflow-x-auto whitespace-pre-wrap break-words max-h-48">
                  {error.stackTrace}
                </pre>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-6 py-4 bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50 rounded-b-lg flex justify-between items-center">
          <button
            onClick={handleCopyAll}
            className="flex items-center gap-2 px-4 py-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-700)] border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-lg hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-600)] transition-colors"
          >
            {copied ? (
              <>
                <svg className="w-4 h-4 text-[color:var(--color-success-green-500)]" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M5 13l4 4L19 7" />
                </svg>
                Copied!
              </>
            ) : (
              <>
                <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M8 5H6a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2v-1M8 5a2 2 0 002 2h2a2 2 0 002-2M8 5a2 2 0 012-2h2a2 2 0 012 2m0 0h2a2 2 0 012 2v3m2 4H10m0 0l3-3m-3 3l3 3" />
                </svg>
                Copy as JSON
              </>
            )}
          </button>
          <button
            onClick={onClose}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-contrast-light)] bg-[color:var(--color-primary-blue-500)] rounded-lg hover:bg-app-primary transition-colors"
          >
            Close
          </button>
        </div>
    </ResponsiveDialog>
  );
}

export function ClearActionsModal({
  open,
  actionCount,
  onCancel,
  onConfirm,
}: {
  open: boolean;
  actionCount: number;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <AlertDialog
      open={open}
      title="Clear all actions?"
      description={`This will permanently delete all ${actionCount} recorded actions. This action cannot be undone.`}
      destructive
      confirmLabel="Clear All"
      closeLabel="Clear all recorded actions"
      onConfirm={onConfirm}
      onCancel={onCancel}
    />
  );
}

export function GenerateWorkflowModal({
  open,
  workflowName,
  onWorkflowNameChange,
  hasUnstableSelectors,
  actionCount,
  generateError,
  isLoading,
  onCancel,
  onGenerate,
}: {
  open: boolean;
  workflowName: string;
  onWorkflowNameChange: (name: string) => void;
  hasUnstableSelectors: boolean;
  actionCount: number;
  generateError: string | null;
  isLoading: boolean;
  onCancel: () => void;
  onGenerate: () => void;
}) {
  if (!open) return null;

  return (
    <ResponsiveDialog open title="Generate Workflow" onClose={onCancel} closeLabel="Cancel workflow generation" size="md" contentPadding="none">
        <div className="px-6 py-4">
          {hasUnstableSelectors && (
            <div className="mb-4 p-3 bg-[color:var(--color-warning-yellow-50)] dark:bg-[color:var(--color-warning-yellow-900)]/20 rounded-lg border border-[color:var(--color-warning-yellow-200)] dark:border-[color:var(--color-warning-yellow-800)]">
              <p className="text-xs text-[color:var(--color-warning-yellow-700)] dark:text-[color:var(--color-warning-yellow-300)]">
                <strong>Note:</strong> Some actions have unstable selectors. The workflow may fail on replay.
                Consider editing selectors before generating.
              </p>
            </div>
          )}

          <p className="text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] mb-4">
            Create a reusable workflow from {actionCount} recorded action{actionCount !== 1 ? 's' : ''}.
          </p>

          <label className="block">
            <span className="text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)]">
              Workflow Name
            </span>
            <input
              type="text"
              value={workflowName}
              onChange={(e) => onWorkflowNameChange(e.target.value)}
              placeholder="e.g., Login Flow, Submit Form, etc."
              className="mt-1 block w-full px-3 py-2 border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-lg bg-app-surface dark:bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)] placeholder-[color:var(--color-neutral-gray-400)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)] focus:border-transparent"
              autoFocus
            />
          </label>

          {generateError && (
            <div className="mt-3 p-3 bg-[color:var(--color-danger-red-50)] dark:bg-[color:var(--color-danger-red-900)]/20 rounded-lg border border-[color:var(--color-danger-red-200)] dark:border-[color:var(--color-danger-red-800)]">
              <p className="text-xs text-[color:var(--color-danger-red-700)] dark:text-[color:var(--color-danger-red-300)]">{generateError}</p>
            </div>
          )}
        </div>
        <div className="px-6 py-4 bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50 rounded-b-lg flex justify-end gap-2">
          <button
            onClick={onCancel}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] hover:text-[color:var(--color-neutral-gray-900)] dark:hover:text-[color:var(--color-contrast-light)] transition-colors"
          >
            Cancel
          </button>
          <button
            onClick={onGenerate}
            disabled={!workflowName.trim() || isLoading}
            className="flex items-center gap-2 px-4 py-2 text-sm font-medium text-[color:var(--color-contrast-light)] bg-[color:var(--color-primary-blue-500)] rounded-lg hover:bg-app-primary focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)] focus:ring-offset-2 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
          >
            {isLoading ? (
              <>
                <svg className="w-4 h-4 animate-spin" fill="none" viewBox="0 0 24 24">
                  <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
                  <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
                </svg>
                Generating...
              </>
            ) : (
              'Generate'
            )}
          </button>
        </div>
    </ResponsiveDialog>
  );
}

export function ReplayResultsModal({
  open,
  isReplaying,
  replayResults,
  replayError,
  onClose,
}: {
  open: boolean;
  isReplaying: boolean;
  replayResults: ReplayPreviewResponse | null;
  replayError: string | null;
  onClose: () => void;
}) {
  if (!open) return null;

  return (
    <ResponsiveDialog
      open
      title="Test Results"
      onClose={onClose}
      closeLabel="Close test results"
      size="md"
      contentPadding="none"
      headerActions={replayResults && (
        <span className={`px-2 py-1 text-xs font-medium rounded-full ${
          replayResults.success
            ? 'bg-[color:var(--color-success-green-100)] text-[color:var(--color-success-green-800)] dark:bg-[color:var(--color-success-green-900)]/30 dark:text-[color:var(--color-success-green-300)]'
            : 'bg-[color:var(--color-danger-red-100)] text-[color:var(--color-danger-red-800)] dark:bg-[color:var(--color-danger-red-900)]/30 dark:text-[color:var(--color-danger-red-300)]'
        }`}>
          {replayResults.success ? 'All Passed' : 'Failed'}
        </span>
      )}
    >
        <div className="flex-1 overflow-y-auto px-6 py-4">
          {isReplaying && !replayResults && (
            <div className="flex flex-col items-center justify-center py-8">
              <svg className="w-8 h-8 animate-spin text-[color:var(--color-primary-blue-500)] mb-3" fill="none" viewBox="0 0 24 24">
                <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
                <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
              </svg>
              <p className="text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">Running test...</p>
              <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-500)] mt-1">Replaying recorded actions</p>
            </div>
          )}

          {replayError && (
            <div className="p-4 bg-[color:var(--color-danger-red-50)] dark:bg-[color:var(--color-danger-red-900)]/20 rounded-lg border border-[color:var(--color-danger-red-200)] dark:border-[color:var(--color-danger-red-800)]">
              <div className="flex items-start gap-3">
                <svg className="w-5 h-5 text-[color:var(--color-danger-red-500)] flex-shrink-0 mt-0.5" fill="currentColor" viewBox="0 0 20 20">
                  <path
                    fillRule="evenodd"
                    d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-7 4a1 1 0 11-2 0 1 1 0 012 0zm-1-9a1 1 0 00-1 1v4a1 1 0 102 0V6a1 1 0 00-1-1z"
                    clipRule="evenodd"
                  />
                </svg>
                <div>
                  <p className="text-sm font-medium text-[color:var(--color-danger-red-800)] dark:text-[color:var(--color-danger-red-200)]">Test Failed</p>
                  <p className="text-xs text-[color:var(--color-danger-red-600)] dark:text-[color:var(--color-danger-red-400)] mt-1">{replayError}</p>
                </div>
              </div>
            </div>
          )}

          {replayResults && (
            <div className="space-y-4">
              <div className="flex items-center gap-4 p-3 bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-700)]/50 rounded-lg">
                <div className="text-center">
                  <p className="text-2xl font-bold text-[color:var(--color-success-green-600)] dark:text-[color:var(--color-success-green-400)]">{replayResults.passed_actions}</p>
                  <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">Passed</p>
                </div>
                <div className="text-center">
                  <p className="text-2xl font-bold text-[color:var(--color-danger-red-600)] dark:text-[color:var(--color-danger-red-400)]">{replayResults.failed_actions}</p>
                  <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)]">Failed</p>
                </div>
                <div className="flex-1 text-right">
                  <p className="text-sm text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]">
                    {(replayResults.total_duration_ms / 1000).toFixed(1)}s total
                  </p>
                  {replayResults.stopped_early && (
                    <p className="text-xs text-[color:var(--color-warning-yellow-600)] dark:text-[color:var(--color-warning-yellow-400)]">Stopped on first failure</p>
                  )}
                </div>
              </div>

              <div className="space-y-2">
                {replayResults.results.map((result, index) => (
                  <div
                    key={result.action_id}
                    className={`p-3 rounded-lg border ${
                      result.success
                        ? 'bg-[color:var(--color-success-green-50)] dark:bg-[color:var(--color-success-green-900)]/10 border-[color:var(--color-success-green-200)] dark:border-[color:var(--color-success-green-800)]'
                        : 'bg-[color:var(--color-danger-red-50)] dark:bg-[color:var(--color-danger-red-900)]/10 border-[color:var(--color-danger-red-200)] dark:border-[color:var(--color-danger-red-800)]'
                    }`}
                  >
                    <div className="flex items-center gap-2">
                      {result.success ? (
                        <svg className="w-4 h-4 text-[color:var(--color-success-green-500)]" fill="currentColor" viewBox="0 0 20 20">
                          <path
                            fillRule="evenodd"
                            d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z"
                            clipRule="evenodd"
                          />
                        </svg>
                      ) : (
                        <svg className="w-4 h-4 text-[color:var(--color-danger-red-500)]" fill="currentColor" viewBox="0 0 20 20">
                          <path
                            fillRule="evenodd"
                            d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-7 4a1 1 0 11-2 0 1 1 0 012 0zm-1-9a1 1 0 00-1 1v4a1 1 0 102 0V6a1 1 0 00-1-1z"
                            clipRule="evenodd"
                          />
                        </svg>
                      )}
                      <span className="text-sm font-medium text-[color:var(--color-neutral-gray-900)] dark:text-[color:var(--color-contrast-light)]">
                        {index + 1}. {result.action_type}
                      </span>
                      <span className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] ml-auto">
                        {result.duration_ms}ms
                      </span>
                    </div>
                    {result.error && (
                      <div className="mt-2 pl-6">
                        <p className="text-xs text-[color:var(--color-danger-red-700)] dark:text-[color:var(--color-danger-red-300)]">{result.error.message}</p>
                        {result.error.selector && (
                          <code className="block mt-1 text-xs font-mono text-[color:var(--color-danger-red-600)] dark:text-[color:var(--color-danger-red-400)] bg-[color:var(--color-danger-red-100)] dark:bg-[color:var(--color-danger-red-900)]/30 px-2 py-1 rounded truncate">
                            {result.error.selector}
                          </code>
                        )}
                        {result.error.code === 'SELECTOR_NOT_FOUND' && (
                          <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1">
                            💡 Try editing the selector to use a more stable attribute
                          </p>
                        )}
                        {result.error.code === 'SELECTOR_AMBIGUOUS' && result.error.match_count && (
                          <p className="text-xs text-[color:var(--color-neutral-gray-500)] dark:text-[color:var(--color-neutral-gray-400)] mt-1">
                            💡 Found {result.error.match_count} elements. Make the selector more specific.
                          </p>
                        )}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        <div className="px-6 py-4 bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50 rounded-b-lg flex justify-end">
          <button
            onClick={onClose}
            className="px-4 py-2 text-sm font-medium text-[color:var(--color-neutral-gray-700)] dark:text-[color:var(--color-neutral-gray-300)] bg-app-surface dark:bg-[color:var(--color-neutral-gray-700)] border border-[color:var(--color-neutral-gray-300)] dark:border-[color:var(--color-neutral-gray-600)] rounded-lg hover:bg-[color:var(--color-neutral-gray-50)] dark:hover:bg-[color:var(--color-neutral-gray-600)] transition-colors"
          >
            Close
          </button>
        </div>
    </ResponsiveDialog>
  );
}

