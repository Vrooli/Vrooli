import { ArrowUpRight } from "lucide-react";

import { useComputeManager } from "../api/compute";
import { Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const copy = strings.capacity;

export function Compute() {
  const { t } = useTranslation();
  const { data: manager, isLoading } = useComputeManager();
  return (
    <div className="panel stack">
      <h2>{t(strings.common.compute)}</h2>
      <p>{t(copy.moved)}</p>
      {isLoading ? (
        <Loading />
      ) : manager ? (
        <div>
          <a className="button primary" href={manager} target="_blank" rel="noopener noreferrer">
            {t(copy.manager)}
            <ArrowUpRight size={17} aria-hidden />
          </a>
        </div>
      ) : (
        <p role="status">{t(copy.offline)}</p>
      )}
    </div>
  );
}
