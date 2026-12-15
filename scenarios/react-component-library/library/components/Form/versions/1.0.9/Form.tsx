/**
 * @libraryId react-component-library:Form
 * @displayName Form
 * @description The form coordination component owning values, defaults, validation timing, dirtiness, submission, autosave, server-error mapping, focus placement, and accessible status announcement.
 * @version 1.0.9
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Form
 * @vrooliComponentSourceSlot forms.form */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import {
  useEffect,
  useId,
  useState,
  type CSSProperties,
  type FormEvent,
  type FormEventHandler,
  type FormHTMLAttributes,
  type ReactNode,
} from "react";
import { type FormPhase, type FormStore } from "@vrooli/react-component-library/FormStore/1";

export type FormValues = Record<string, unknown>;

export type FormMode = "controlled" | "uncontrolled" | "native";

export type FormSubmitHandler<TValues extends FormValues> = (
  values: TValues,
) => void | Promise<void>;

export interface FormProps<TValues extends FormValues = FormValues>
  extends Omit<FormHTMLAttributes<HTMLFormElement>, "onSubmit" | "onReset" | "title"> {
  mode?: FormMode;
  store?: FormStore<TValues>;
  onSubmit?: FormSubmitHandler<TValues> | FormEventHandler<HTMLFormElement>;
  onReset?: (() => void) | FormEventHandler<HTMLFormElement>;
  children: ReactNode;
  title?: ReactNode;
  description?: ReactNode;
  footer?: ReactNode;
  idleStatus?: string;
  className?: string;
  style?: CSSProperties;
}

const styles = `
  [data-rcl-form] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-lg); min-inline-size: 0; overflow-wrap: break-word; color: var(--color-foreground); }
  [data-rcl-form-header] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xs); min-inline-size: 0; }
  [data-rcl-form-title] { color: var(--color-foreground); font: var(--text-title); letter-spacing: var(--text-title-tracking); }
  [data-rcl-form-description] { max-inline-size: 60ch; color: var(--color-muted-foreground); font: var(--text-body); }
  [data-rcl-form-body] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-md); min-inline-size: 0; }
  [data-rcl-form-footer] { min-inline-size: 0; display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-sm); padding-block-start: var(--space-sm); border-block-start: 1px solid var(--color-border); }
  [data-rcl-form-status] { min-inline-size: 0; max-inline-size: 100%; color: var(--color-muted-foreground); font: var(--text-caption); }
  [data-rcl-form-status][data-phase="error"] { color: color-mix(in srgb, var(--color-danger) 70%, var(--color-foreground)); }
  [data-rcl-form-status][data-phase="success"] { color: color-mix(in srgb, var(--color-success) 70%, var(--color-foreground)); }
  [data-rcl-form-conflict] { display: flex; align-items: flex-start; gap: var(--space-2xs); padding: var(--space-sm); border: 1px solid color-mix(in srgb, var(--color-warning) 42%, var(--color-border)); border-radius: var(--radius-control); background: color-mix(in srgb, var(--color-warning) 9%, var(--color-surface)); color: var(--color-foreground); font: var(--text-body); }
  [data-rcl-form-conflict-mark] { display: inline-grid; place-items: center; flex: 0 0 auto; inline-size: 1.125rem; block-size: 1.125rem; margin-block-start: .125rem; border: 1px solid currentColor; border-radius: 50%; color: color-mix(in srgb, var(--color-warning) 70%, var(--color-foreground)); font: 700 .6875rem/1 system-ui, sans-serif; }
`;

const phaseMessage: Record<FormPhase, string> = {
  idle: "Ready to save.",
  validating: "Checking your changes…",
  submitting: "Saving your changes…",
  saving: "Saving a draft…",
  success: "Changes saved.",
  error: "Review the highlighted fields and try again.",
  offline: "Changes are queued until you reconnect.",
};

function useFormState<TValues extends FormValues>(store?: FormStore<TValues>) {
  const [, rerender] = useState(0);
  useEffect(() => {
    if (!store) return;
    return store.subscribe(() => rerender((count) => count + 1));
  }, [store]);
  return store?.get();
}

export const Form = withClassName(function Form<TValues extends FormValues = FormValues>({
  mode,
  store,
  onSubmit,
  onReset,
  children,
  title,
  description,
  footer,
  idleStatus,
  className,
  style,
  id,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  ...props
}: FormProps<TValues>) {
  const resolvedMode: FormMode = mode ?? (store ? "controlled" : "uncontrolled");
  const state = useFormState(store);
  const generatedStatusId = useId().replace(/:/g, "");
  const statusId = `${id ?? `rcl-form-${generatedStatusId}`}-status`;
  const phase = state?.phase ?? "idle";
  const busy = phase === "validating" || phase === "submitting" || phase === "saving";
  const status = state?.error ?? (phase === "idle" ? idleStatus : undefined) ?? phaseMessage[phase];
  const hasConflict = Boolean(state?.conflict);

  if (resolvedMode === "native") {
    return (
      <form
        {...props}
        id={id}
        className={className}
        style={style}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        onSubmit={onSubmit as FormEventHandler<HTMLFormElement> | undefined}
        onReset={onReset}
      >
        {children}
      </form>
    );
  }

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (store && onSubmit) {
      await store.submit(async (values) => {
        await (onSubmit as FormSubmitHandler<TValues>)(values);
        return undefined;
      });
      return;
    }
    if (store) await store.validate();
    else if (onSubmit) void (onSubmit as FormSubmitHandler<TValues>)({} as TValues);
  };

  const reset = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    store?.reset();
    (onReset as (() => void) | undefined)?.();
  };

  return (
    <>
      <StyleSheet libraryId="react-component-library:Form" version="1.0.9" css={styles} />
      <form
        data-testid="forms.form"
        {...props}
        id={id}
        className={className}
        style={style}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-describedby={statusId}
        aria-busy={busy || undefined}
        data-rcl-form="true"
        data-form-mode={resolvedMode}
        data-phase={phase}
        onSubmit={(event) => void submit(event)}
        onReset={reset}
      >
        {(title || description) && (
          <header data-rcl-form-header>
            {title && <div data-rcl-form-title>{title}</div>}
            {description && <div data-rcl-form-description>{description}</div>}
          </header>
        )}
        {hasConflict && (
          <div data-rcl-form-conflict role="alert">
            <span data-rcl-form-conflict-mark aria-hidden="true">
              !
            </span>
            <span>{state?.conflict?.message}</span>
          </div>
        )}
        <div data-rcl-form-body>{children}</div>
        <div data-rcl-form-footer>
          <div
            id={statusId}
            data-rcl-form-status
            data-phase={phase}
            role="status"
            aria-live="polite"
          >
            {status}
          </div>
          {footer}
        </div>
      </form>
    </>
  );
});
