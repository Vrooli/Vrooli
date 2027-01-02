/**
 * @libraryId react-component-library:Inline
 * @displayName Inline
 * @description One release compatibility alias for Stack.
 * @version 1.1.3-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Inline
 * @vrooliComponentSourceSlot primitives.inline */
import { forwardRef } from "react";
import { Stack, type StackProps } from "../../../Stack/versions/1.2.4-draft.1/Stack";

export type InlineProps = StackProps;

export const Inline = forwardRef<HTMLDivElement, InlineProps>(
  ({ gap = "sm", axis = "row", wrap = false, align = "center", ...props }, ref) => (
    <Stack
      {...props}
      axis={axis}
      wrap={wrap}
      gap={gap}
      align={align}
      data-testid="primitives.inline"
      ref={ref}
      data-rcl-inline
    />
  ),
);
