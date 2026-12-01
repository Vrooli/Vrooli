/**
 * @libraryId react-component-library:PendingSyncBadge
 * @displayName PendingSyncBadge
 * @description A concise live status for pending account synchronization.
 * @version 1.0.6
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:PendingSyncBadge */
export type PendingSyncBadgeProps = { pending: number; className?: string };

/** Announces how many changes are waiting to sync; renders nothing when none are. */
export const PendingSyncBadge = withClassName(function PendingSyncBadge({
  pending,
}: PendingSyncBadgeProps) {
  return pending > 0 ? (
    <span role="status" data-testid="monetization.pending-sync-badge">
      {pending} pending sync
    </span>
  ) : null;
});
