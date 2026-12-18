/**
 * @libraryId react-component-library:CommandButton
 * @displayName CommandButton
 * @description The async-aware action progressing through idle, pending, progress, success, failure, retry, and cancellation without the consumer writing any glue, while holding stable dimensions throughout.
 * @version 1.0.11
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:CommandButton
 * @vrooliComponentSourceSlot controls.command-button */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { forwardRef, type CSSProperties, type ReactNode } from "react";
import { Button, type ButtonProps } from "@vrooli/react-component-library/Button/2";
import { useAsyncAction, type AsyncAction } from "@vrooli/react-component-library/useAsyncAction/1";

/* Every state label inherits the button's own foreground, which holds contrast
   on every Button variant's fill. The state is carried by the glyph and the
   words, never by a tone colour laid over the fill. */
const styles = `
[data-rcl-command-button] { max-inline-size: 100%; block-size: auto; }
/* The four state labels share one grid cell, so the button holds the width of the widest and
   never shifts between states. Each is a single line: a label longer than the room is cut
   with an ellipsis, and the full text stays in the status announcement. */
[data-rcl-command-button-labels] { display: inline-grid; grid-template-columns: minmax(0, 1fr); align-items: center; min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-command-button-label] { grid-area: 1 / 1; display: inline-flex; align-items: center; justify-content: center; gap: var(--space-2xs); min-inline-size: 0; opacity: 0; pointer-events: none; }
[data-rcl-command-button-label][data-active="true"] { opacity: 1; pointer-events: auto; }
[data-rcl-command-button-text] { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-command-button-glyph], [data-rcl-command-button-spinner] { flex: 0 0 auto; }
[data-rcl-command-button-spinner] { inline-size: var(--space-sm); block-size: var(--space-sm); border: var(--border-strong) solid color-mix(in srgb, currentColor 28%, transparent); border-block-start-color: currentColor; border-radius: var(--radius-pill); animation: rcl-command-button-spin var(--dur-moderate) linear infinite; }

@keyframes rcl-command-button-spin { to { transform: rotate(360deg); } }

`;

export interface CommandButtonProps
  extends Omit<ButtonProps, "children" | "pending" | "pendingLabel"> {
  children: ReactNode;
  className?: string;
  action?: AsyncAction<unknown> | (() => Promise<unknown>);
  pendingLabel?: ReactNode;
  successLabel?: ReactNode;
  errorLabel?: ReactNode;
  onSuccess?: (value: unknown) => void;
  onError?: (error: unknown) => void;
  statusStyle?: CSSProperties;
}

export const CommandButton = forwardRef<HTMLButtonElement, CommandButtonProps>(
  function CommandButton(
    {
      action,
      children,
      disabled,
      errorLabel = "Try again",
      onClick,
      onError,
      onSuccess,
      pendingLabel = "Working…",
      statusStyle,
      successLabel = "Done",
      ...props
    },
    ref,
  ) {
    const actionController = useAsyncAction(action ?? (() => Promise.resolve(undefined)), {
      onError,
      onSuccess,
    });
    const state = action ? actionController.status : "idle";
    const busy = state === "pending";
    const statusMessage =
      state === "pending"
        ? pendingLabel
        : state === "success"
          ? successLabel
          : state === "error"
            ? errorLabel
            : state === "cancelled"
              ? "Cancelled"
              : undefined;

    return (
      <>
        <StyleSheet
          libraryId="react-component-library:CommandButton"
          version="1.0.11"
          css={styles}
        />
        <Button
          data-testid="controls.command-button"
          {...props}
          ref={ref}
          disabled={disabled || busy}
          aria-busy={busy || undefined}
          aria-disabled={disabled || busy || undefined}
          data-rcl-command-button="true"
          data-rcl-command-state={state}
          onClick={(event) => {
            onClick?.(event);
            if (!action || event.defaultPrevented || disabled || busy) return;
            void actionController.run().catch(() => undefined);
          }}
        >
          <span
            data-rcl-command-button-labels
            style={statusStyle}
            data-testid="command-button-labels"
          >
            <span
              data-rcl-command-button-label
              data-state="idle"
              data-active={state === "idle"}
              aria-hidden={state !== "idle"}
            >
              <span data-rcl-command-button-text>{children}</span>
            </span>
            <span
              data-rcl-command-button-label
              data-state="pending"
              data-active={state === "pending"}
              aria-hidden={state !== "pending"}
            >
              <span aria-hidden="true" data-rcl-command-button-spinner />
              <span data-rcl-command-button-text>{pendingLabel}</span>
            </span>
            <span
              data-rcl-command-button-label
              data-state="success"
              data-active={state === "success"}
              aria-hidden={state !== "success"}
            >
              <span aria-hidden="true" data-rcl-command-button-glyph>
                ✓
              </span>
              <span data-rcl-command-button-text>{successLabel}</span>
            </span>
            <span
              data-rcl-command-button-label
              data-state="error"
              data-active={state === "error"}
              aria-hidden={state !== "error"}
            >
              <span aria-hidden="true" data-rcl-command-button-glyph>
                !
              </span>
              <span data-rcl-command-button-text>{errorLabel}</span>
            </span>
          </span>
        </Button>
        <span
          className="rcl-visually-hidden"
          data-rcl-command-button-status
          role="status"
          aria-live="polite"
          aria-atomic="true"
        >
          {statusMessage}
        </span>
      </>
    );
  },
);
