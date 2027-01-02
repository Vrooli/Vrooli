import { useParams } from "react-router-dom";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ConceptDetail } from "../features/concepts/ConceptDetail";
import { ConceptList } from "../features/concepts/ConceptList";
import { ConceptWall } from "../features/concepts/ConceptWall";
import { QualityLedger } from "../features/ledger/QualityLedger";
import { useTranslation } from "../i18n";
import { StudioFrame } from "../layout/StudioFrame";

/**
 * The review queue. It opens the same concept view as Concepts; only the
 * sidebar differs, listing what is waiting in the order it should be read.
 * `ledger` is the cross-book view of the same feedback.
 */
export function ReviewPage({ ledger = false }: { ledger?: boolean }) {
  const { t } = useTranslation();
  const { key } = useParams();
  return (
    <div data-testid={selectors.pages.review} className="studio-route">
      <StudioFrame section="review" listLabel={t(strings.concepts.reviewListLabel)} hasDetail={ledger || Boolean(key)} list={<ConceptList mode="review" selectedKey={key} />}>
        {ledger ? <QualityLedger /> : key ? <ConceptDetail conceptKey={key} origin="review" /> : <ConceptWall mode="review" />}
      </StudioFrame>
    </div>
  );
}
