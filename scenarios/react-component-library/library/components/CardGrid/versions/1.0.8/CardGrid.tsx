/**
 * @libraryId react-component-library:CardGrid
 * @displayName Card Grid
 * @description A restrained responsive card arrangement that establishes a raised surface context for repeated records without turning every page section into a floating panel.
 * @version 1.0.8
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:CardGrid
 * @vrooliComponentSourceSlot patterns.card-grid */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

import { Children, type HTMLAttributes, type ReactNode } from "react";
import { SurfaceProvider } from "@vrooli/react-component-library/Contracts/1";

const styles = `
[data-rcl-card-grid] { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr)); gap: var(--space-md); min-inline-size: 0; }
[data-rcl-card-grid] > * { min-inline-size: 0; overflow-wrap: break-word; }
[data-rcl-card-grid-empty] { grid-column: 1 / -1; margin: 0; padding: var(--space-md); color: color-mix(in srgb, var(--color-muted-foreground) 65%, var(--color-foreground)); font: var(--text-body); }
`;

export interface CardGridProps extends HTMLAttributes<HTMLDivElement> {
  children: ReactNode;
  /** Shown in the grid when it has no children; without it an empty grid stays empty. */
  empty?: ReactNode;
}

export const CardGrid = withClassName(function CardGrid({
  children,
  empty,
  className,
  ...props
}: CardGridProps) {
  return (
    <SurfaceProvider data-testid="patterns.card-grid" value={{ elevation: "raised" }}>
      <div {...props} className={className} data-rcl-card-grid data-rcl-context-elevation="raised">
        <StyleSheet libraryId="react-component-library:CardGrid" version="1.0.8" css={styles} />
        {Children.count(children) === 0 && empty != null ? (
          <p data-rcl-card-grid-empty role="status">
            {empty}
          </p>
        ) : (
          children
        )}
      </div>
    </SurfaceProvider>
  );
});
