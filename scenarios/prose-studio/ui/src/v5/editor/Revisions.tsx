import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { Link, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { MessageSquareText } from "lucide-react";
import { desk, type Project } from "../desk";
import { type Feedback, active, path, requestPath } from "./data";
import type { Workspace } from "./useDraft";
import { Proposal } from "./Proposal";
import { History } from "./History";
type Props = {
  w: Workspace;
  project: Project;
  view: string;
  selection: string;
  clear: () => void;
};
export default function Revisions(props: Props) {
  const { t } = useTranslation();

  const { w, project, view } = props;
  const { piece: p } = w;
  const [params] = useSearchParams();
  const requestId = params.get("request") ?? "";
  const query = useQuery({
    queryKey: ["feedback", requestId],
    queryFn: () => desk<Feedback>(requestPath(requestId)),
    enabled: !!requestId,
    refetchInterval: (q) =>
      q.state.data && active(q.state.data) ? 1400 : false,
  });
  const request = query.data?.pieceId === p.id ? query.data : undefined;
  const history = view === "versions";
  const review =
    request?.status === "available" || request?.status === "applied";
  return (
    <main id="rv">
      <div className="rvNav">
        <Link to={path(p.id)}>{t(strings.studioEditor.write)}</Link>
        <span>
          <em>
            {project.title} <i>/</i>
          </em>{" "}
          {p.title}
        </span>
        {history ? (
          <Link className="rvLink" to={path(p.id, "revise")}>
            <MessageSquareText size={17} />
            {t(strings.studioEditor.giveFeedback)}
          </Link>
        ) : (
          <Link className="outline" to={path(p.id, "versions")}>
            {t(strings.studioEditor.versions)}
          </Link>
        )}
      </div>
      <h1>
        {history
          ? t(strings.studioEditor.versions)
          : view === "takes"
            ? t(strings.studioEditor.compareTakes)
            : review
              ? t(strings.studioEditor.reviewChanges)
              : t(strings.studioEditor.giveFeedback)}
      </h1>
      {history ? (
        <History w={w} revision={params.get("revision")} />
      ) : requestId && !request ? (
        <p role="status">
          {query.error?.message ??
            (query.data
              ? t(strings.studioEditor.thisRequestBelongsToAnotherPiece)
              : t(strings.studioEditor.retrievingFeedback))}
        </p>
      ) : (
        <Proposal
          key={requestId + ":" + String(review)}
          {...props}
          request={request}
        />
      )}
    </main>
  );
}
