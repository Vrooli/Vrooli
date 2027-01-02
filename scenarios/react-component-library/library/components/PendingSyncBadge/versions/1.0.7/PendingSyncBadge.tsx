/**
 * @libraryId react-component-library:PendingSyncBadge
 * @displayName PendingSyncBadge
 * @description A concise live status for pending account synchronization.
 * @version 1.0.7
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

/** @vrooliComponentSource react-component-library:PendingSyncBadge */
export type PendingSyncBadgeProps = { pending: number; className?: string };

const styleSheet = `
[data-rcl-pending-sync-badge] { display: inline-block; box-sizing: border-box; max-inline-size: 100%; min-inline-size: min(10rem, 100%); overflow-wrap: break-word; }
`;

/** Announces how many changes are waiting to sync; renders nothing when none are. */
export const PendingSyncBadge = withClassName(function PendingSyncBadge({
  pending,
}: PendingSyncBadgeProps) {
  useLibraryStyleSheet("react-component-library:PendingSyncBadge", "1.0.7", styleSheet);
  return pending > 0 ? (
    <span role="status" data-testid="monetization.pending-sync-badge" data-rcl-pending-sync-badge>
      {pending} pending sync
    </span>
  ) : null;
});
