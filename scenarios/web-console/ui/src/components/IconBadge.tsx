import type { ReactNode } from "react";
import { NotificationBadge } from "@vrooli/react-component-library/NotificationBadge/1";

/** Place in Button.icon. Button's label slot clips anything outside its text box. */
export function IconBadge({count, testId, children}: {count?: number; testId: string; children: ReactNode}) {
  return <NotificationBadge data-testid={testId} data-wc-icon-badge="" value={count} dot={count === undefined}>
    {children}
  </NotificationBadge>;
}
