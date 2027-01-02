import type { ReactNode } from "react";
import { NotificationBadge, type NotificationBadgeSegment } from "@vrooli/react-component-library/NotificationBadge/1";

/** Place in Button.icon. Button's label slot clips anything outside its text box. */
export function IconBadge({count, testId, children, segments, badgeLabel}: {
  count?: number;
  testId: string;
  children: ReactNode;
  segments?: NotificationBadgeSegment[];
  badgeLabel?: string;
}) {
  return <NotificationBadge
    data-testid={testId}
    data-wc-icon-badge=""
    value={count}
    dot={segments ? false : count === undefined}
    segments={segments}
    badgeLabel={badgeLabel}
  >
    {children}
  </NotificationBadge>;
}
