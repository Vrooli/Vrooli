/**
 * @libraryId react-component-library:Select
 * @displayName Select
 * @description Single-selection control with native form field, compact filter and context-integrated toolbar presentations.
 * @version 2.0.4-draft.1
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { forwardRef, type ChangeEvent, type SelectHTMLAttributes } from "react";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

export interface SelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

export interface SelectProps
  extends Omit<SelectHTMLAttributes<HTMLSelectElement>, "children" | "multiple"> {
  options: SelectOption[];
  placeholder?: string;
  variant?: "field" | "compact" | "toolbar";
  testId?: string;
  "data-testid"?: string;
  /** Value-only callback for callers that do not need the native event. */
  onValueChange?: (value: string) => void;
}

const styles = `
[data-rcl-select] {
  box-sizing: border-box;
  inline-size: 100%;
  max-inline-size: 100%;
  min-inline-size: 0;
  min-block-size: var(--tap-target-min);
  padding: var(--space-xs) var(--space-sm);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-field);
  color: var(--color-foreground);
  font: var(--text-body);
  transition: border-color var(--dur-quick) var(--ease-standard), background-color var(--dur-quick) var(--ease-standard), box-shadow var(--dur-quick) var(--ease-standard);
}
[data-rcl-select][data-variant="toolbar"] { background: transparent; border-color: transparent; }
[data-rcl-select][data-variant="toolbar"]:hover:not(:disabled) { background: var(--color-surface-muted); }
[data-rcl-select]:hover:not(:disabled):not([data-variant="toolbar"]) { border-color: var(--color-border-strong); }
[data-rcl-select]:focus-visible { outline: none; border-color: var(--color-focus); box-shadow: var(--focus-ring); }
[data-rcl-select][aria-invalid="true"] { border-color: var(--color-danger); }
[data-rcl-select][aria-invalid="true"]:hover:not(:disabled) { border-color: var(--color-danger); }
[data-rcl-select]:disabled { cursor: not-allowed; opacity: var(--opacity-disabled); }
[data-rcl-select]:is([data-variant="compact"], [data-variant="toolbar"]) {
  inline-size: auto;
  max-inline-size: 100%;
  min-inline-size: 0;
  padding-block: var(--space-3xs);
  font: var(--text-body-sm);
}
[data-rcl-select][data-variant="compact"] { min-inline-size: min(10rem, 100%); }
[data-rcl-select][data-variant="toolbar"] { padding-inline: var(--space-2xs); }
@media (pointer: coarse) {
  [data-rcl-select] { font-size: max(16px, var(--text-body-size)); }
  [data-rcl-select]:is([data-variant="compact"], [data-variant="toolbar"]) {
    font-size: max(16px, var(--text-body-sm-size));
  }
}
@media (prefers-reduced-motion: reduce) {
  [data-rcl-select] { transition: none; }
}
@media (forced-colors: active) {
  [data-rcl-select]:focus-visible { outline: 2px solid SelectedItem; outline-offset: 2px; box-shadow: none; }
}
`;

export const Select = forwardRef<HTMLSelectElement, SelectProps>(function Select(
  {
    options,
    placeholder,
    variant = "field",
    testId = "forms.select",
    "data-testid": dataTestId,
    onChange,
    onValueChange,
    value,
    defaultValue,
    ...props
  },
  ref,
) {
  const handleChange = (event: ChangeEvent<HTMLSelectElement>) => {
    onChange?.(event);
    onValueChange?.(event.currentTarget.value);
  };

  return (
    <>
      <StyleSheet libraryId="react-component-library:Select" version="2.0.4-draft.1" css={styles} />
      <select
        {...props}
        ref={ref}
        value={value}
        defaultValue={
          value === undefined
            ? (defaultValue ?? (placeholder !== undefined ? "" : undefined))
            : undefined
        }
        data-rcl-select
        data-rcl-selector="forms.select"
        data-variant={variant}
        data-testid={dataTestId ?? testId}
        onChange={handleChange}
      >
        {placeholder !== undefined && (
          <option value="" disabled={props.required || undefined}>
            {placeholder}
          </option>
        )}
        {options.map((option) => (
          <option key={option.value} value={option.value} disabled={option.disabled}>
            {option.label}
          </option>
        ))}
      </select>
    </>
  );
});
