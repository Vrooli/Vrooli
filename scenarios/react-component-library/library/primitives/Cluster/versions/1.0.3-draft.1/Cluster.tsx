/**
 * @libraryId react-component-library:Cluster
 * @displayName Cluster
 * @description One release compatibility alias for Stack.
 * @version 1.0.3-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Cluster
 * @vrooliComponentSourceSlot primitives.cluster */
import { forwardRef } from "react";
import { Stack, type StackProps } from "../../../Stack/versions/1.2.4-draft.1/Stack";

export type ClusterProps = StackProps;

export const Cluster = forwardRef<HTMLDivElement, ClusterProps>(
  ({ gap = "sm", axis = "row", wrap = true, align = "baseline", ...props }, ref) => (
    <Stack
      {...props}
      axis={axis}
      wrap={wrap}
      gap={gap}
      align={align}
      data-testid="primitives.cluster"
      ref={ref}
    />
  ),
);
