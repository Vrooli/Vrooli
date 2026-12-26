import { Navigate } from "react-router-dom";

import { strings } from "../consts/strings";
import { useConcepts } from "../hooks/useStudioData";
import { useTranslation } from "../i18n";

/** Open where the work is: the review queue when anything waits, else the concepts. */
export function HomeRedirect() {
  const { t } = useTranslation();
  const concepts = useConcepts();
  if (concepts.isPending) return <p className="studio-centered" role="status">{t(strings.concepts.loading)}</p>;
  const waiting = concepts.data ? concepts.data.counts.awaiting + concepts.data.counts.attention : 0;
  return <Navigate to={waiting > 0 ? "/review" : "/concepts"} replace />;
}
