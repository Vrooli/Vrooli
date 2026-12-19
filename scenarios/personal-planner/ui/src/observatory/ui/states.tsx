import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

/** Quiet placeholder while a page's code or first data loads. */
export function PageLoading() {
  const { t } = useTranslation();
  return <p className="muted" role="status" style={{ padding: "40px 0" }}>{t(strings.observatory.common.loading)}</p>;
}

/** A failed read, with the server's reason and a retry. */
export function LoadError({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const { t } = useTranslation();
  const message = error instanceof Error ? error.message : String(error);
  return (
    <div className="glass card" role="alert">
      <p style={{ margin: 0 }}>{t(strings.observatory.common.loadFailed, { message })}</p>
      {onRetry ? <button type="button" className="btn sm" style={{ marginTop: 10 }} onClick={onRetry}>{t(strings.observatory.common.retry)}</button> : null}
    </div>
  );
}
