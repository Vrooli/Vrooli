import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";
import { ClipboardList } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { WorkItemStatus } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";

import { workClient } from "../../api/work";
import { AdaptivePageHeader } from "../../components/AdaptivePageHeader";
import { ObservatoryScene } from "../../components/ObservatoryScene";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./search.css";

const copy = strings.plannerSearch;

export function WorkItemPage() {
  const { t } = useTranslation();
  const [params] = useSearchParams();
  const workId = params.get("id") ?? "";
  const work = useQuery({
    queryKey: ["work-detail", workId],
    queryFn: async ({ signal }) => {
      const { workItem } = await workClient.getWorkItem({ id: workId }, { signal });
      if (!workItem) throw new ConnectError("Work item unavailable", Code.NotFound);
      return workItem;
    },
    enabled: Boolean(workId),
    retry: false,
  });

  return <ObservatoryScene kind="plan"><section className="planner-surface planner-search" aria-labelledby="work-detail-heading">
    <AdaptivePageHeader headingId="work-detail-heading" className="planner-page-header"
      leading={<span className="planner-page-mark" aria-hidden="true"><ClipboardList size={21} /></span>}
      title={work.data?.title ?? t(copy.kind.work)} />
    <div className="planner-search-panel">
      {work.isLoading && <p role="status">{t(copy.detailLoading)}</p>}
      {!workId && <p role="status">{t(copy.detailMissing)}</p>}
      {work.isError && <div className="planner-search-error">
        <p role="alert">{t(ConnectError.from(work.error).code === Code.NotFound ? copy.detailMissing : copy.detailUnavailable)}</p>
        {ConnectError.from(work.error).code !== Code.NotFound && <Button variant="secondary" type="button" onClick={() => void work.refetch()}>{t(copy.retry)}</Button>}
      </div>}
      {work.data && <>
        <p>{work.data.sourceLabel || t(strings.app.title)} · {work.data.status === WorkItemStatus.COMPLETE ? t(copy.complete) : work.data.status === WorkItemStatus.ARCHIVED ? t(copy.archived) : work.data.remainingMinutes > 0 ? t(copy.remaining, { count: work.data.remainingMinutes }) : t(copy.noEstimate)}</p>
        {work.data.description && <p className="planner-work-description">{work.data.description}</p>}
      </>}
      <Link className="planner-search-back" to="/search">{t(copy.title)}</Link>
    </div>
  </section></ObservatoryScene>;
}
