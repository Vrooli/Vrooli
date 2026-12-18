import type { ReactNode } from "react";

import {
  usePreviewEnvironment,
  type PreviewEnvironmentState,
} from "../workbench/component/previewEnvironment";

/** The real, persisted environment hook, for tests that drive the controls. */
export function WithEnvironment({
  children,
}: {
  children: (environment: PreviewEnvironmentState) => ReactNode;
}) {
  return <>{children(usePreviewEnvironment())}</>;
}
