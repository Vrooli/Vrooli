/**
 * AsyncOperationDrawer - Slide-out drawer for async operation details and history.
 *
 * Shows full operation details including progress, skills, result JSON, and actions.
 * Can also display history of completed operations with pagination.
 */

import { useState, useEffect, useCallback } from "react";
import { ChevronRight } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import type { AsyncStatusUpdate } from "../../hooks/useAsyncStatus";
import { OperationDetail, HistoryList, formatToolName } from "./AsyncOperationParts";

interface AsyncOperationDrawerProps {
  isOpen: boolean;
  onClose: () => void;
  /** Specific operation to show, or null for history view */
  operation: AsyncStatusUpdate | null;
  /** Tool arguments JSON - used to extract and display skills */
  toolArguments?: string;
  completedOperations: AsyncStatusUpdate[];
  /** Map of tool_call_id to arguments JSON for history items */
  argumentsMap?: Map<string, string>;
  onRefresh: (toolCallId: string) => Promise<void>;
  onCancel: (toolCallId: string) => Promise<void>;
  onInsertReference: (operation: AsyncStatusUpdate) => void;
  onLoadMoreHistory: () => Promise<void>;
  hasMoreHistory: boolean;
}

export function AsyncOperationDrawer({
  isOpen,
  onClose,
  operation,
  toolArguments,
  completedOperations,
  argumentsMap,
  onRefresh,
  onCancel,
  onInsertReference,
  onLoadMoreHistory,
  hasMoreHistory,
}: AsyncOperationDrawerProps) {
  const [selectedOp, setSelectedOp] = useState<AsyncStatusUpdate | null>(operation);

  // Sync selectedOp with operation prop
  useEffect(() => {
    setSelectedOp(operation);
  }, [operation]);

  const handleBack = useCallback(() => {
    setSelectedOp(null);
  }, []);

  // Get arguments for the selected operation
  const getSelectedOpArguments = (): string | undefined => {
    if (!selectedOp) return undefined;
    if (operation && selectedOp.tool_call_id === operation.tool_call_id) {
      return toolArguments;
    }
    return argumentsMap?.get(selectedOp.tool_call_id);
  };

  return (
    <FullPageDrawer
      open={isOpen}
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={selectedOp ? formatToolName(selectedOp.tool_name) : "Operation History"}
      closeLabel="Close operation details"
      headerActions={selectedOp ? (
        <Button variant="ghost" size="xs" onClick={handleBack} className="h-7 px-2" shape="square" aria-label="Back to operation history">
          <ChevronRight className="h-4 w-4 rotate-180" />
        </Button>
      ) : undefined}
      contentPadding="none"
    >
        {/* Content */}
        {selectedOp ? (
          <OperationDetail
            operation={selectedOp}
            toolArguments={getSelectedOpArguments()}
            onRefresh={onRefresh}
            onCancel={onCancel}
            onInsertReference={onInsertReference}
          />
        ) : (
          <HistoryList
            operations={completedOperations}
            onSelectOperation={setSelectedOp}
            onLoadMore={onLoadMoreHistory}
            hasMore={hasMoreHistory}
            onInsertReference={onInsertReference}
          />
        )}
    </FullPageDrawer>
  );
}
