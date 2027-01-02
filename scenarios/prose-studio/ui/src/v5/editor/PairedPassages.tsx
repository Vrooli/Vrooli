import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { Piece } from "../desk";
import type { Comparison } from "./comparison";
import { path } from "./data";

function Quote({
  signal,
  title,
}: {
  signal: Comparison["local"];
  title: string;
}) {
  return (
    <>
      <span className="tag" dir="auto">
        {title}
      </span>
      <div className="pfQuote" dir="auto">
        {signal.before}
        <mark>{signal.quote}</mark>
        {signal.after}
      </div>
    </>
  );
}

export function PairedPassages({
  piece,
  id,
  pair,
}: {
  piece: Piece;
  id: string;
  pair: Comparison;
}) {
  const { t } = useTranslation();
  const { peer } = pair;
  return (
    <>
      <Quote signal={pair.local} title={piece.title} />
      <div className="pfEvidence">
        <Quote
          signal={pair.other}
          title={peer?.title ?? t(strings.studioEditor.source)}
        />
        {peer && (
          <Link
            className="link"
            to={path(
              peer.id,
              "proof?mode=Continuity&finding=" + encodeURIComponent(id),
            )}
          >
            {t(strings.studioEditor.readEditRelatedPiece)}
          </Link>
        )}
      </div>
    </>
  );
}
