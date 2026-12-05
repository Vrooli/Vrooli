/**
 * @libraryId react-component-library:Chip
 * @displayName Chip
 * @description The interactive compact value component supporting selection, removal, leading icons or avatars, keyboard operation, and overflow within a cluster.
 * @version 1.0.9
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Chip */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

import type { ButtonHTMLAttributes, ReactNode } from "react";

export interface ChipProps extends Pick<ButtonHTMLAttributes<HTMLButtonElement>, "aria-label"> {
  children: ReactNode;
  selected?: boolean;
  onClick?: () => void;
}

// A chip is a single-line control: the label never breaks inside a word and a
// label longer than the chip's box is cut with an ellipsis.
const styleSheet = `
[data-rcl-chip] {
  box-sizing: border-box;
  min-block-size: var(--control-size-sm);
  max-inline-size: 100%;
  padding-block: var(--space-3xs);
  padding-inline: var(--space-sm);
  border: var(--border-thin) solid var(--color-border);
  border-radius: var(--radius-pill);
  background: var(--color-surface-muted);
  color: var(--color-foreground);
  font: inherit;
  font-weight: 650;
  min-inline-size: 0;
}
[data-rcl-chip-label] {
  display: block;
  min-inline-size: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
[data-rcl-chip][aria-pressed="true"] {
  background: var(--color-primary);
  color: var(--color-primary-foreground);
}
`;

export const Chip = withClassName(function Chip({
  children,
  selected = false,
  onClick,
  "aria-label": ariaLabel,
}: ChipProps) {
  useLibraryStyleSheet("react-component-library:Chip", "1.0.9", styleSheet);
  return (
    <button
      data-testid="primitives.chip"
      data-rcl-chip
      type="button"
      aria-pressed={selected}
      aria-label={ariaLabel}
      onClick={onClick}
    >
      <span data-rcl-chip-label>{children}</span>
    </button>
  );
});
