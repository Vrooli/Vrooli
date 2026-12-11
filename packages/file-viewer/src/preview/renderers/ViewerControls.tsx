import { CopyIconButton, type CopyIconButtonProps } from "@vrooli/react-component-library/CopyIconButton";
import { useFileViewerText } from "../../i18n/context.js";
import { strings } from "../../i18n/strings.js";
import { copyText } from "../../lib/clipboard.js";
import { Button, type ButtonProps } from "@vrooli/react-component-library/Button/2";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import { forwardRef, type ComponentProps, type InputHTMLAttributes } from "react";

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

type ViewerSearchProps = Omit<InputHTMLAttributes<HTMLInputElement>, "children" | "defaultValue" | "onChange" | "onSubmit" | "size" | "type" | "value"> & {
  value?: string;
  onValueChange?: (value: string) => void;
  clearLabel?: string;
  loading?: boolean;
  loadingLabel?: string;
  testId?: string;
};

export const ViewerSearch = forwardRef<HTMLInputElement, ViewerSearchProps>(
  function ViewerSearch({ className, ...props }, ref) {
    return <div className="min-w-0 flex-1">
      <SearchInput {...props} ref={ref} appearance="toolbar" shape="rounded" size="sm" className={className} />
    </div>;
  },
);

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
        className={className ? `shrink-0 ${className}` : "shrink-0"}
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
        className={className ? `shrink-0 ${className}` : "shrink-0"}
        {...props}
      />
    );
  },
);

export function ViewerCopyButton({ label, row = false, ...props }: Omit<CopyIconButtonProps, "aria-label"> & { label: string; row?: boolean }) {
  const { t } = useFileViewerText();
  const button = <CopyIconButton {...props} aria-label={label} size="sm" shape="rounded"
    writeText={copyText} copiedLabel={t(strings.viewer.copied)} failedLabel={t(strings.artifactPreview.copyFailed)} />;
  return row ? <div className="fv-menu-copy">{button}<span aria-hidden="true">{label}</span></div> : button;
}
