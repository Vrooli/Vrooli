/**
 * @libraryId react-component-library:ValidationAdapter
 * @displayName ValidationAdapter
 * @description Connects the form runtime to JSON Schema, Zod-like schemas, or server-side validation through one normalized issue format carrying field path, message, and severity.
 * @version 1.0.6
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useId } from "react";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

export type OperatorInputKind =
  | "secret"
  | "choice"
  | "confirm"
  | "path"
  | "enum"
  | "boolean"
  | "duration"
  | "confirmation";
export interface OperatorInput {
  id: string;
  kind: OperatorInputKind;
  label: string;
  description?: string;
  required?: boolean;
  defaultValue?: string | boolean;
  options?: Array<{ label: string; value: string }>;
  candidates?: Array<{
    label: string;
    value: string;
    status?: string;
    risk?: string;
    remediation?: string;
  }>;
  validation?: string;
}
export interface ValidationAdapterProps {
  inputs?: OperatorInput[];
  values?: Record<string, string | boolean>;
  onChange?: (id: string, value: string | boolean) => void;
  className?: string;
}

export function toGeneratedFields(inputs: OperatorInput[] = []) {
  return inputs.map((input) => ({
    name: input.id,
    label: input.label,
    description: input.description,
    required: input.required,
    defaultValue: input.defaultValue,
    options: input.options ?? input.candidates?.map((c) => ({ label: c.label, value: c.value })),
    type:
      input.kind === "boolean" || input.kind === "confirm" || input.kind === "confirmation"
        ? "checkbox"
        : input.kind === "secret"
          ? "text"
          : input.kind === "choice" || input.kind === "enum"
            ? "select"
            : "text",
  }));
}

const styleSheet = `
[data-rcl-validation-adapter] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-md); min-inline-size: 0; color: var(--color-foreground); overflow-wrap: break-word; }
[data-rcl-validation-adapter-field] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xs); min-inline-size: 0; }
[data-rcl-validation-adapter-field][data-kind-control="checkbox"] { grid-template-columns: auto minmax(0, 1fr); align-items: center; column-gap: var(--space-sm); }
[data-rcl-validation-adapter-label] { font: var(--text-label); }
[data-rcl-validation-adapter-description] { color: var(--color-muted-foreground); font: var(--text-caption); }
[data-rcl-validation-adapter-field][data-kind-control="checkbox"] [data-rcl-validation-adapter-description] { grid-column: 2; }
[data-rcl-validation-adapter-control] { box-sizing: border-box; inline-size: 100%; min-inline-size: 0; min-block-size: var(--tap-target-min); padding: var(--space-2xs) var(--space-sm); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-control); background: var(--color-field); color: var(--color-foreground); font: inherit; }
[data-rcl-validation-adapter-control]:focus-visible { outline: 2px solid var(--color-focus); outline-offset: 2px; }
[data-rcl-validation-adapter-control][type="checkbox"] { inline-size: var(--tap-target-min); padding: 0; accent-color: var(--color-primary); }
`;

/** Collects the answers a run is waiting on, one labelled control per question. */
export default function ValidationAdapter({
  inputs = [],
  values = {},
  onChange,
  className = "",
}: ValidationAdapterProps) {
  const libraryStrings = useStrings();
  const baseId = useId();
  useLibraryStyleSheet("react-component-library:ValidationAdapter", "1.0.6", styleSheet);
  const testId = "react-component-library:ValidationAdapter";
  return (
    <section
      className={className || undefined}
      aria-label={libraryStrings("validation-adapter.questions", "Outstanding questions")}
      data-rcl-validation-adapter
    >
      {inputs.map((input) => {
        const controlId = `${baseId}-${input.id}`;
        const descriptionId = input.description ? `${controlId}-description` : undefined;
        const checkbox =
          input.kind === "boolean" || input.kind === "confirm" || input.kind === "confirmation";
        const choices = input.options ?? input.candidates;
        const common = {
          id: controlId,
          "aria-describedby": descriptionId,
          "aria-required": input.required || undefined,
          "data-testid": testId,
          "data-rcl-validation-adapter-control": "",
        };
        return (
          <div
            key={input.id}
            data-rcl-validation-adapter-field
            data-kind-control={checkbox ? "checkbox" : undefined}
          >
            {checkbox ? (
              <input
                {...common}
                type="checkbox"
                checked={Boolean(values[input.id] ?? input.defaultValue)}
                onChange={(e) => onChange?.(input.id, e.target.checked)}
              />
            ) : null}
            <label htmlFor={controlId} data-rcl-validation-adapter-label>
              {input.label}
              {input.required ? " *" : ""}
            </label>
            {input.description ? (
              <small id={descriptionId} data-rcl-validation-adapter-description>
                {input.description}
              </small>
            ) : null}
            {checkbox ? null : input.kind === "secret" ? (
              <input
                {...common}
                type="password"
                autoComplete="new-password"
                value={String(values[input.id] ?? "")}
                onChange={(e) => onChange?.(input.id, e.target.value)}
              />
            ) : choices ? (
              <select
                {...common}
                value={String(values[input.id] ?? input.defaultValue ?? "")}
                onChange={(e) => onChange?.(input.id, e.target.value)}
              >
                <option value="">{libraryStrings("validation-adapter.select", "Select…")}</option>
                {choices.map((option) => (
                  <option key={option.value} value={option.value}>
                    {option.label}
                  </option>
                ))}
              </select>
            ) : (
              <input
                {...common}
                type="text"
                value={String(values[input.id] ?? input.defaultValue ?? "")}
                onChange={(e) => onChange?.(input.id, e.target.value)}
              />
            )}
          </div>
        );
      })}
    </section>
  );
}
