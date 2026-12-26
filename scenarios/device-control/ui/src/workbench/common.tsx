import { ChevronLeft, ChevronRight } from "lucide-react";
import { useTranslation } from "@/i18n";
import { statusKey } from "./runStatus";

export function Badge({ status }: { status: string }) {
  const { t } = useTranslation("workbench");
  const key=statusKey(status);
  const label=key?t(key):status;
  return <span className="pill wb-badge" data-status={status}>{label}</span>;
}

export function Pages({ first, shown, total, update }: { first: number; shown: number; total: number; update: (next: number) => void }) {
  const { t } = useTranslation("workbench");
  if (!first && shown === total) return null;
  return <div className="row wb-pages">
    <small>{t("range", { first: first + 1, last: first + shown, total })}</small>
    <button className="icon" aria-label={t("previousPage")} disabled={!first} onClick={() => update(-1)}><ChevronLeft className="back-arrow" /></button>
    <button className="icon" aria-label={t("nextPage")} disabled={first + shown >= total} onClick={() => update(1)}><ChevronRight className="back-arrow" /></button>
  </div>;
}
