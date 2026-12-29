import type { ReactNode } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import cabin from "./art/0.svg";
import lighthouse from "./art/1.svg";
import marsh from "./art/2.svg";
import city from "./art/3.svg";
import harbour from "./art/4.svg";
import night from "./art/5.svg";
const covers = [cabin, lighthouse, marsh, city, harbour, night];
export function Art({ index }: { index: number }) {
  return <img className="tx-art" alt="" src={covers[index] ?? cabin} />;
}
export function Notice({
  error,
  retry,
}: {
  error: Error | null;
  retry?: () => unknown;
}) {
  const { t } = useTranslation();

  return error ? (
    <div role="alert" className="tr-issue">
      {error.message}{" "}
      {retry && (
        <button type="button" onClick={() => void retry()}>
          {t(strings.studioTraining.retry)}{" "}
        </button>
      )}
    </div>
  ) : null;
}
export function Fact({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="tr-fact">
      <span>{label}</span>
      <strong>{children}</strong>
    </div>
  );
}
export function Field({
  title,
  name,
  testId,
  value = "",
  placeholder,
  rows,
  required = false,
}: {
  title: string;
  name: string;
  testId?: string;
  value?: string;
  placeholder?: string;
  rows?: number;
  required?: boolean;
}) {
  const props = {
    "data-testid": testId,
    name,
    placeholder,
    defaultValue: value,
    required,
  };
  return (
    <label>
      {title}
      {rows ? <textarea rows={rows} {...props} /> : <input {...props} />}
    </label>
  );
}
