/**
 * @libraryId react-component-library:OfflineState
 * @displayName OfflineState
 * @description The connectivity composition explaining what still works offline, what has been queued, when the surface last synchronized, and what reconnection will do.
 * @version 1.0.7
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:OfflineState */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type { ReactNode } from "react";
import { AsyncBoundary } from "@vrooli/react-component-library/AsyncBoundary/1";

export interface OfflineStateProps {
  /** Shown as a retry action while the connection is gone. */
  onRetry?: () => void | Promise<void>;
  /** Content that stays visible beside the offline notice, such as a saved snapshot. */
  children?: ReactNode;
}

export const OfflineState = withClassName(function OfflineState({
  onRetry,
  children,
}: OfflineStateProps) {
  return (
    <AsyncBoundary data-testid="feedback.offline-state" status="offline" retry={onRetry}>
      {children}
    </AsyncBoundary>
  );
});
