/**
 * @libraryId react-component-library:Stack
 * @displayName Stack
 * @description The vertical layout primitive giving consistent spacing, alignment, optional separators, wrapping, responsive values, and a choice of semantic element.
 * @version 1.2.4-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Stack
 * @vrooliComponentSourceSlot primitives.stack */
import {
  forwardRef,
  type CSSProperties,
  type HTMLAttributes,
  type ReactElement,
  type RefAttributes,
  type Ref,
} from "react";
import "./Stack.css";

export type StackMeasure = "none" | "narrow" | "content" | "wide";

interface StackStyleProps {
  gap?: string;
  align?: CSSProperties["alignItems"];
  justify?: CSSProperties["justifyContent"];
  textAlign?: CSSProperties["textAlign"];
  measure?: StackMeasure;
  inset?: string;
  insetBlock?: string;
  insetInline?: string;
}

export type StackProps = StackStyleProps & HTMLAttributes<HTMLDivElement> & { as?: "div" };
export type StackSectionProps = StackStyleProps & HTMLAttributes<HTMLElement> & { as: "section" };

interface StackComponent {
  (props: StackProps & RefAttributes<HTMLDivElement>): ReactElement | null;
  (props: StackSectionProps & RefAttributes<HTMLElement>): ReactElement | null;
}

export const Stack = forwardRef<HTMLElement, StackProps | StackSectionProps>(
  (
    {
      gap = "md",
      align,
      justify,
      textAlign,
      measure = "none",
      inset,
      insetBlock,
      insetInline,
      as = "div",
      className,
      style,
      ...props
    },
    forwardedRef,
  ) => {
    const attributes = {
      className,
      "data-rcl-stack": true,
      "data-gap": gap,
      "data-align": align,
      "data-justify": justify,
      "data-text-align": textAlign,
      "data-measure": measure,
      "data-inset": inset,
      "data-inset-block": insetBlock,
      "data-inset-inline": insetInline,
      style,
      ...props,
    };

    if (as === "section") {
      return (
        <section
          data-testid="primitives.stack"
          ref={forwardedRef as Ref<HTMLElement>}
          {...attributes}
        />
      );
    }

    return (
      <div
        data-testid="primitives.stack"
        ref={forwardedRef as Ref<HTMLDivElement>}
        {...attributes}
      />
    );
  },
) as unknown as StackComponent;
