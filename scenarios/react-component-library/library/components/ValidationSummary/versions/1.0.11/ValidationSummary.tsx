/**
 * @libraryId react-component-library:ValidationSummary
 * @displayName ValidationSummary
 * @description The form-level error summary grouping actionable failures, linking to the fields they concern, taking focus at the right moment, and avoiding duplication of every field message.
 * @version 1.0.11
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:ValidationSummary
 * @vrooliComponentSourceSlot forms.validation-summary */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { useEffect, useId, useState, type CSSProperties, type ReactNode } from "react";
import { type FormStore } from "@vrooli/react-component-library/FormStore/1";

export interface ValidationSummaryProps<
  TValues extends Record<string, unknown> = Record<string, unknown>,
> {
  store?: FormStore<TValues>;
  errors?: Partial<Record<keyof TValues, string | undefined>>;
  fieldLabels?: Partial<Record<keyof TValues, ReactNode>>;
  title?: ReactNode;
  onFocusField?: (field: keyof TValues) => void;
  className?: string;
  style?: CSSProperties;
}

const styles = `
  [data-rcl-validation-summary] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-xs); min-inline-size: min(12rem, 100%); overflow-wrap: break-word; padding: var(--space-md); border: 1px solid color-mix(in srgb, var(--color-danger) 45%, var(--color-border)); border-radius: var(--radius-control); background: color-mix(in srgb, var(--color-danger) 7%, var(--color-surface)); color: var(--color-foreground); }
  [data-rcl-validation-summary-title] { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: var(--space-xs); color: var(--color-danger); font: var(--text-label); }
  [data-rcl-validation-summary-mark] { display: inline-grid; place-items: center; flex: 0 0 auto; inline-size: 1.25rem; block-size: 1.25rem; border: 1px solid currentColor; border-radius: 50%; font: 700 .75rem/1 system-ui, sans-serif; }
  [data-rcl-validation-summary-list] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-3xs); margin: 0; padding-inline-start: calc(1.25rem + var(--space-xs)); font: var(--text-body); }
  [data-rcl-validation-summary-list] a { color: var(--color-danger); text-decoration-thickness: .1em; text-underline-offset: .15em; }
`;

function useFormSnapshot<TValues extends Record<string, unknown>>(store?: FormStore<TValues>) {
  const [, rerender] = useState(0);
  useEffect(() => {
    if (!store) return;
    return store.subscribe(() => rerender((count) => count + 1));
  }, [store]);
  return store?.get();
}

export const ValidationSummary = withClassName(function ValidationSummary<
  TValues extends Record<string, unknown> = Record<string, unknown>,
>({
  store,
  errors,
  fieldLabels,
  title,
  onFocusField,
  className,
  style,
}: ValidationSummaryProps<TValues>) {
  const libraryStrings = useStrings();
  // A blank title would leave the alert without a name, so it falls back too.
  title =
    title || libraryStrings("forms.validation-summary.review-these-fields", "Review these fields");
  const state = useFormSnapshot(store);
  const headingId = useId().replace(/:/g, "");
  const stateErrors = state
    ? (Object.fromEntries(
        (Object.entries(state.fields) as Array<[keyof TValues, { error?: string }]>)
          .filter(([, field]) => field.error)
          .map(([field, value]) => [field, value.error]),
      ) as Partial<Record<keyof TValues, string | undefined>>)
    : {};
  const fieldErrors = errors ?? stateErrors;
  const entries = (
    Object.entries(fieldErrors) as Array<[keyof TValues, string | undefined]>
  ).filter(([, message]) => Boolean(message));
  if (entries.length === 0) return null;
  return (
    <>
      <StyleSheet
        libraryId="react-component-library:ValidationSummary"
        version="1.0.11"
        css={styles}
      />
      <section
        className={className}
        style={style}
        data-rcl-validation-summary="true"
        role="alert"
        aria-labelledby={headingId}
      >
        <div id={headingId} data-rcl-validation-summary-title>
          <span data-rcl-validation-summary-mark aria-hidden="true">
            !
          </span>
          <span>{title}</span>
        </div>
        <ul data-rcl-validation-summary-list>
          {entries.map(([field, message]) => (
            <li key={String(field)}>
              <a
                data-testid="forms.validation-summary"
                href={`#${String(field)}`}
                onClick={() => onFocusField?.(field)}
              >
                {fieldLabels?.[field] ?? String(field)}
              </a>
              {": "} {message}
            </li>
          ))}
        </ul>
      </section>
    </>
  );
});
