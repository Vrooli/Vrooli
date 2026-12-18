/**
 * Debug modal showing full pipeline store state as JSON.
 *
 * Uses a snapshot approach to avoid React error 185: "Cannot update
 * component while rendering a different component". The store is polled
 * every 2s, so subscribing during render causes race conditions.
 */

import { useState, useCallback } from "react";
import { Copy, Check, RefreshCw } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { usePipelineStore } from "../../store";
import { writeToClipboard } from "../../lib/browser";

/** Helper to extract store state snapshot */
function getStoreSnapshot() {
  const state = usePipelineStore.getState();
  return {
    scenarioName: state.scenarioName,
    pipelineId: state.pipelineId,
    pipelineStatus: state.pipelineStatus,
    runStatus: state.runStatus,
    errorInfo: state.errorInfo,
    isPolling: state.isPolling,
    pollIntervalMs: state.pollIntervalMs,
    bundleResult: state.bundleResult,
    preflightResult: state.preflightResult,
    generateResult: state.generateResult,
    buildResult: state.buildResult,
    smokeTestResult: state.smokeTestResult,
    deployResult: state.deployResult,
    stageLogs: state.stageLogs,
    pipelineHistory: state.pipelineHistory,
    preflightSecrets: state.preflightSecrets,
    preflightOverride: state.preflightOverride,
  };
}

interface DebugJsonModalProps {
  open: boolean;
  onClose: () => void;
}

export function DebugJsonModal({ open, onClose }: DebugJsonModalProps) {
  const [copied, setCopied] = useState(false);

  // Don't render anything if not open
  if (!open) return null;

  return (
    <DebugJsonModalContent
      onClose={onClose}
      copied={copied}
      setCopied={setCopied}
    />
  );
}

interface DebugJsonModalContentProps {
  onClose: () => void;
  copied: boolean;
  setCopied: (value: boolean) => void;
}

function DebugJsonModalContent({
  onClose,
  copied,
  setCopied,
}: DebugJsonModalContentProps) {
  // Snapshot state on mount to avoid render-during-render issues (React error 185).
  // The store polls every 2s, so subscribing would cause re-renders during render.
  // Use useState with lazy initializer to capture state once on mount.
  const [storeState, setStoreState] = useState(getStoreSnapshot);

  const handleRefresh = useCallback(() => {
    setStoreState(getStoreSnapshot());
  }, []);

  // Safe JSON stringify that handles non-serializable values
  const jsonString = JSON.stringify(
    storeState,
    (_key, value: unknown) => {
      if (value instanceof Date) return value.toISOString();
      if (typeof value === "function") return "[Function]";
      if (value === undefined) return null;
      if (typeof value === "bigint") return value.toString();
      return value;
    },
    2,
  );

  const handleCopy = async () => {
    const result = await writeToClipboard(jsonString);
    if (result.success) {
      setCopied(true);
      setTimeout(() => {
        setCopied(false);
      }, 2000);
    }
  };

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title="Pipeline Store Debug"
      closeLabel="Close pipeline store debug"
      dismissAffordance="close"
      ariaLabel="Pipeline store debug"
      size="lg"
      headerActions={
        <>
          <Button type="button" variant="outline" size="sm" onClick={handleRefresh} title="Refresh snapshot" shape="square">
            <RefreshCw className="h-4 w-4" />
            Refresh
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={() => void handleCopy()} shape="square">
            {copied ? <><Check className="h-4 w-4 text-[color:var(--color-success-green-400)]" />Copied</> : <><Copy className="h-4 w-4" />Copy</>}
          </Button>
        </>
      }
      subheader={<p className="px-4 py-2 text-sm text-app-muted-foreground">Full pipeline store state for debugging purposes.</p>}
      contentClassName="min-h-0 overflow-auto p-4"
      panelClassName="!max-h-[90dvh] !bg-[color:var(--color-neutral-slate-950)]/90"
    >
      <pre className="rounded-lg bg-app-surface/80 p-4 text-xs text-[color:var(--color-neutral-slate-300)] font-mono whitespace-pre-wrap break-words">
        {jsonString}
      </pre>
    </ResponsiveDialog>
  );
}
