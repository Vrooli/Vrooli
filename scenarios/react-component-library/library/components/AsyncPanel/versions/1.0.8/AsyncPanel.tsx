/**
 * @libraryId react-component-library:AsyncPanel
 * @displayName Async Panel
 * @description Reusable async panel component implementation for the React component library.
 * @version 1.0.8
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import type { ReactNode } from "react";
import {
  ExperienceSurface,
  type ExperienceSurfaceState,
} from "@vrooli/react-component-library/ExperienceSurface/1";

export interface AsyncPanelProps {
  surfaceId: string;
  state: ExperienceSurfaceState;
  children?: ReactNode;
  loading?: ReactNode;
  empty?: ReactNode;
  partial?: ReactNode;
  error?: ReactNode;
  onRetry?: () => void;
  /** Caller-owned localized announcement for loading, partial, or error states. */
  statusMessage?: string;
  className?: string;
}

const fallback: Record<ExperienceSurfaceState, string> = {
  loading: "Loading…",
  ready: "",
  empty: "Nothing to show yet.",
  partial: "Some information is unavailable.",
  error: "This section could not be loaded.",
  static: "",
};

// AsyncPanel presents common lifecycle states while ExperienceSurface remains
// the source of semantic runtime evidence. It intentionally owns no card,
// grid, or page-shell styling so scenarios retain their visual composition.
export const AsyncPanel = withClassName(function AsyncPanel({
  surfaceId,
  state,
  children,
  loading,
  empty,
  partial,
  error,
  onRetry,
  statusMessage: statusMessageOverride,
  className,
}: AsyncPanelProps) {
  const libraryStrings = useStrings();
  const content =
    state === "ready" || state === "static"
      ? children
      : state === "loading"
        ? (loading ?? <p>{fallback.loading}</p>)
        : state === "empty"
          ? (empty ?? <p>{fallback.empty}</p>)
          : state === "partial"
            ? (partial ?? <p>{fallback.partial}</p>)
            : (error ?? (
                <>
                  <p>{fallback.error}</p>
                  {onRetry ? (
                    <button
                      type="button"
                      data-testid="react-component-library:AsyncPanel"
                      onClick={onRetry}
                    >
                      {libraryStrings("async-panel.retry", "Retry")}
                    </button>
                  ) : null}
                </>
              ));
  const statusMessage =
    state === "loading" || state === "partial" || state === "error"
      ? (statusMessageOverride ?? fallback[state])
      : undefined;
  return (
    <ExperienceSurface
      surfaceId={surfaceId}
      state={state}
      statusMessage={statusMessage}
      className={className}
    >
      {content}
    </ExperienceSurface>
  );
});
