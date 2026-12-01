/**
 * @libraryId react-component-library:Skeleton
 * @displayName Skeleton
 * @description The structure-aware loading placeholder that reserves the final layout and can represent text, media, avatars, rows, and custom shapes.
 * @version 1.0.7
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:Skeleton
 * @vrooliComponentSourceSlot primitives.skeleton */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import type { HTMLAttributes } from "react";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

const styleSheet = `
[data-rcl-skeleton] { display: block; box-sizing: border-box; min-block-size: var(--skeleton-line-height, 1rem); min-inline-size: 3rem; border-radius: var(--radius-sm); background: var(--color-surface-muted); }
`;

export const Skeleton = withClassName(function Skeleton({
  label,
  style,
  ...props
}: HTMLAttributes<HTMLDivElement> & { label?: string }) {
  useLibraryStyleSheet("react-component-library:Skeleton", "1.0.7", styleSheet);
  const libraryStrings = useStrings();
  // A blank label would leave the status without a name, so it falls back too.
  label = label?.trim() ? label : libraryStrings("primitives.skeleton.loading", "Loading");
  return (
    <div
      data-testid="primitives.skeleton"
      role="status"
      aria-label={label}
      data-skeleton="true"
      data-rcl-skeleton
      style={style}
      {...props}
    />
  );
});
