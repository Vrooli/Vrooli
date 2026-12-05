import { Button, type ButtonProps } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import { forwardRef, type ComponentProps } from "react";

/**
 * The viewer's one control vocabulary.
 *
 * The shell and every renderer use these two wrappers so a row never mixes a
 * pill with a square control, a 40px icon with a 28px one, or a bordered
 * button with a ghost link that happens to sit next to it. Variants express
 * intent; size and shape are decided here once.
 *
 * `size="sm"` is the visual size (36px). ControlBase still expands the hit
 * target to 44px on touch, so density never costs a tap target.
 */
export type ViewerButtonVariant = "primary" | "secondary" | "ghost";

export const viewerButtonBaseClass = "shrink-0";

/**
 * Tool-row fields (search, sort, filters) are one rung below a form control:
 * 36px tall, the same corner family as the icon buttons beside them, and 16px
 * text below the small breakpoint so iOS does not zoom the drawer when a field
 * takes focus.
 */
export const viewerFieldClass = "h-9 min-w-0 rounded-md border border-fv-default bg-fv-surface-input px-2 text-base text-fv-text-secondary outline-none focus-visible:ring-2 focus-visible:ring-fv-accent disabled:opacity-40 aria-disabled:opacity-50 sm:text-xs";

/** A tool-row `<select>`: the same field plus the viewer's own chevron and the
 * end padding that keeps that mark clear of the value (`fv-select` in the
 * package stylesheet owns the appearance). */
export const viewerSelectClass = `${viewerFieldClass} fv-select pe-7`;

export const viewerSearchFieldClass = `${viewerFieldClass} ps-8 pe-8`;

/**
 * Breadcrumb segments are navigation, not form actions: they keep a text-link
 * weight beside the icon row while sharing one hit area and focus ring.
 */
export const viewerBreadcrumbClass = "inline-flex min-h-8 shrink-0 items-center rounded-md px-1.5 text-xs text-fv-text-muted outline-none transition hover:bg-fv-surface-input hover:text-fv-text-primary focus-visible:ring-2 focus-visible:ring-fv-accent";

/** The current location is not a destination; it has no hover or focus state. */
export const viewerBreadcrumbCurrentClass = "inline-flex min-h-8 min-w-0 shrink-0 items-center overflow-hidden whitespace-nowrap px-1.5 text-xs font-semibold text-fv-text-primary";

export const ViewerButton = forwardRef<HTMLButtonElement, Omit<ButtonProps, "size" | "shape" | "density">>(
  function ViewerButton({ variant = "secondary", className, ...props }, ref) {
    return (
      <Button
        ref={ref}
        variant={variant}
        size="sm"
        shape="square"
        density="compact"
        className={[viewerButtonBaseClass, className].filter(Boolean).join(" ")}
        {...props}
      />
    );
  },
);

type IconButtonProps = ComponentProps<typeof IconButton>;

/** A square icon control at the same 36px visual size as ViewerButton. */
export const ViewerIconButton = forwardRef<HTMLButtonElement, Omit<IconButtonProps, "size" | "shape" | "denseTapTarget">>(
  function ViewerIconButton({ surface = "ghost", className, ...props }, ref) {
    return (
      <IconButton
        ref={ref}
        surface={surface}
        size="sm"
        shape="rounded"
        className={[viewerButtonBaseClass, className].filter(Boolean).join(" ")}
        {...props}
      />
    );
  },
);
