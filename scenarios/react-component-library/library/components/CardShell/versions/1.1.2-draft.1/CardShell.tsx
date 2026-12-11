/**
 * @libraryId react-component-library:CardShell
 * @displayName CardShell
 * @description Row chrome for scenario-owned cards with selection, disabled, cursor, focus, and press states.
 * @version 1.1.2-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/* eslint-disable jsx-a11y/no-static-element-interactions, jsx-a11y/no-noninteractive-tabindex */
/** @vrooliComponentSource react-component-library:CardShell
 * @vrooliComponentSourceSlot data-display.card-shell */
/*
 * Accessibility model. A card is a container for content and controls, so it
 * is not a widget: it carries no role, no tab stop and no state attributes of
 * its own. In a row of a collection the collection owns the row's role and
 * keyboard cursor, the selection rail's checkbox is the explicit selection
 * control, and an actions slot holds its own buttons; a click anywhere on the
 * card is a pointer shortcut for the same actions.
 *
 * Only a card that is purely pressable (`interactive`, an `onPress`, no
 * selection rail and no actions slot) is one control and becomes
 * `role="button"` with a tab stop; its children must then be non-interactive.
 */
import { type KeyboardEvent, type ReactNode } from "react";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { SelectionControl } from "@vrooli/react-component-library/SelectionControl/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";

export interface RowSelection {
  selectionMode: boolean;
  selected: boolean;
  disabled?: boolean;
  disabledReason?: string;
  onToggleSelect?: () => void;
}

export interface CardShellProps {
  children: ReactNode;
  selection?: RowSelection;
  isCursor?: boolean;
  onPress?: () => void;
  actionsSlot?: ReactNode;
  className?: string;
  testId?: string;
  interactive?: boolean;
  selectLabel?: string;
}

const css = `
[data-rcl-card-shell] { box-sizing: border-box; position: relative; display: grid; inline-size: 100%; min-inline-size: 0; grid-template-columns: minmax(0, 1fr); align-items: stretch; overflow: hidden; border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-card); background: var(--color-surface-raised); color: var(--color-foreground); transition: box-shadow var(--dur-quick) var(--ease-standard), border-color var(--dur-quick) var(--ease-standard), transform var(--dur-quick) var(--ease-standard); }
[data-rcl-card-shell][data-selection-mode=true] { grid-template-columns: auto minmax(0, 1fr); }
[data-rcl-card-shell][data-has-actions=true] { grid-template-columns: minmax(0, 1fr) auto; }
[data-rcl-card-shell][data-selection-mode=true][data-has-actions=true] { grid-template-columns: auto minmax(0, 1fr) auto; }
[data-rcl-card-shell][data-selected=true] { border-color: var(--color-primary); box-shadow: 0 0 0 2px color-mix(in srgb, var(--color-primary) 20%, transparent); }
[data-rcl-card-shell][data-cursor=true] { outline: 2px solid var(--color-focus); outline-offset: -2px; }
[data-rcl-card-shell][data-interactive=true]:active { transform: scale(.995); }
[data-rcl-card-shell][data-disabled=true] > [data-rcl-card-rail], [data-rcl-card-shell][data-disabled=true] [data-rcl-card-body] { opacity: .68; }
[data-rcl-card-shell][data-interactive=true] { cursor: pointer; }
[data-rcl-card-shell][role=button]:focus-visible { outline: var(--border-strong) solid var(--color-focus); outline-offset: 2px; }
[data-rcl-card-shell] [data-rcl-card-rail] { display: grid; place-items: start center; min-inline-size: 3.25rem; padding: var(--space-md) var(--space-xs) var(--space-md) var(--space-sm); border-inline-end: 1px solid var(--color-border-subtle); background: color-mix(in srgb, var(--color-surface-muted) 42%, transparent); }
[data-rcl-card-shell] [data-rcl-card-content] { box-sizing: border-box; display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-xs); inline-size: 100%; min-inline-size: 0; padding: var(--space-md); overflow-wrap: break-word; }
[data-rcl-card-shell] [data-rcl-card-actions] { display: flex; align-items: flex-start; justify-content: center; min-inline-size: var(--tap-target-min); }
[data-rcl-card-shell] [data-rcl-card-actions] button { min-block-size: var(--tap-target-min); min-inline-size: var(--tap-target-min); border: 0; background: transparent; color: var(--color-muted-foreground); cursor: pointer; }
[data-rcl-card-shell] [data-rcl-card-actions] button:hover { color: var(--color-foreground); background: var(--color-surface-muted); }
[data-rcl-card-shell] [data-rcl-card-reason] { font: var(--text-caption); color: var(--color-foreground); overflow-wrap: break-word; }
`;

export const CardShell = withClassName(function CardShell({
  children,
  selection,
  isCursor = false,
  onPress,
  actionsSlot,
  className,
  testId = "data-display.card-shell",
  interactive = true,
  selectLabel,
}: CardShellProps) {
  const strings = useStrings();
  const selectionMode = selection?.selectionMode === true;
  const toggleSelection = () => {
    if (!selection?.disabled) selection?.onToggleSelect?.();
  };
  const handlePress = () => {
    if (!interactive || selection?.disabled) return;
    if (selectionMode) toggleSelection();
    else onPress?.();
  };
  // One control: nothing inside it may be interactive, so it can be the button.
  const pressable = interactive && !selectionMode && !actionsSlot && onPress !== undefined;
  const handleKeyboard = (event: KeyboardEvent<HTMLDivElement>) => {
    if (!pressable || selection?.disabled || (event.key !== "Enter" && event.key !== " ")) return;
    event.preventDefault();
    onPress();
  };

  return (
    <>
      <StyleSheet libraryId="react-component-library:CardShell" version="1.1.2-draft.1" css={css} />
      <div
        data-rcl-card-shell
        data-selection-mode={selectionMode || undefined}
        data-has-actions={actionsSlot ? true : undefined}
        data-selected={selection?.selected || undefined}
        data-disabled={selection?.disabled || undefined}
        data-cursor={isCursor || undefined}
        data-interactive={interactive || undefined}
        aria-disabled={pressable ? selection?.disabled || undefined : undefined}
        role={pressable ? "button" : undefined}
        className={className}
        data-testid={testId}
        tabIndex={pressable ? 0 : undefined}
        onClick={interactive ? handlePress : undefined}
        onKeyDown={pressable ? handleKeyboard : undefined}
      >
        {selectionMode ? (
          <div
            data-rcl-card-rail
            onClick={(event) => event.stopPropagation()}
            onKeyDown={(event) => event.stopPropagation()}
          >
            <SelectionControl
              kind="checkbox"
              aria-label={
                selectLabel ?? strings("data-display.card-shell.select-row", "Select row")
              }
              checked={selection.selected}
              disabled={selection.disabled}
              onCheckedChange={() => toggleSelection()}
            />
          </div>
        ) : null}
        <div data-rcl-card-content>
          <div data-rcl-card-body>{children}</div>
          {selection?.disabled && selection.disabledReason ? (
            <span data-rcl-card-reason>{selection.disabledReason}</span>
          ) : null}
        </div>
        {actionsSlot ? <div data-rcl-card-actions>{actionsSlot}</div> : null}
      </div>
    </>
  );
});
