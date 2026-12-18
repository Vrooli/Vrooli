/**
 * @libraryId react-component-library:CollapsibleRegion
 * @displayName CollapsibleRegion
 * @description Controlled semantic region using shared Presence for interruptible enter and exit, reduced motion, and no layout animation. Closed content stays mounted but is inert.
 * @version 1.0.5-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:CollapsibleRegion */
import { Presence } from "@vrooli/react-component-library/Presence/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import type { ReactNode } from "react";

export const CollapsibleRegion = withClassName(function CollapsibleRegion({
  open = true,
  children,
}: {
  open?: boolean;
  children?: ReactNode;
}) {
  return (
    <Presence present={open} initial={false} keepMounted>
      <div
        data-testid="motion.collapsible-region"
        data-collapsible-region
        data-open={open}
        aria-hidden={!open || undefined}
      >
        {children}
      </div>
    </Presence>
  );
});
