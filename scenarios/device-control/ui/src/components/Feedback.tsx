import { AlertCircle, ArrowLeft, LoaderCircle, X } from "lucide-react";
import { useLayoutEffect, useId, useRef, type ReactNode } from "react";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { errorMessage } from "../lib/errorMessage";

export function Loading({ children }: { children?: ReactNode }) {
  const { t } = useTranslation();
  return (
    <div className="row loading" role="status">
      <LoaderCircle className="spin" size={18} aria-hidden />
      {children ?? t(strings.common.loading)}
    </div>
  );
}

export function Failure({ error, retry, heading }: { error: unknown; retry?: () => void; heading?: string }) {
  const { t } = useTranslation();
  if (!error) return null;
  return (
    <div className="failure row wrap" role="alert">
      <AlertCircle size={19} aria-hidden />
      <div className="grow">
        {heading && <strong>{heading}</strong>}
        <p>{errorMessage(error, t)}</p>
      </div>
      {retry && (
        <button type="button" onClick={retry}>
          {t(strings.common.retry)}
        </button>
      )}
    </div>
  );
}

export function Sheet({
  title,
  children,
  close,
  back,
}: {
  title: string;
  children: ReactNode;
  close: () => void;
  back?: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const ref = useRef<HTMLDialogElement>(null);
  // Close while the native dialog is still connected so the browser can
  // restore keyboard focus to its opener before React removes the sheet.
  useLayoutEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      className="sheet"
      ref={ref}
      aria-labelledby={id}
      onCancel={(event) => {
        event.preventDefault();
        close();
      }}
    >
      <div className="sheet-title row">
        {back && (
          <button type="button" className="ghost icon" onClick={back} aria-label={t(strings.common.back)}>
            <ArrowLeft size={19} className="back-arrow" aria-hidden />
          </button>
        )}
        <h2 className="grow" id={id}>
          {title}
        </h2>
        <button type="button" className="ghost icon" onClick={close} aria-label={t(strings.common.close)}>
          <X size={20} aria-hidden />
        </button>
      </div>
      {children}
    </dialog>
  );
}
