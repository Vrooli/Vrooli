import { X } from "lucide-react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Slider } from "@vrooli/react-component-library/Slider/1";

import type { Ratings } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { versionNumber } from "../../lib/bookFormat";
import type { Aspect } from "./aspects";
import { AssessorMark } from "./AssessorMark";
import type { ReferenceRating } from "./reference";

interface RatingsPanelProps {
  id: string;
  aspects: readonly Aspect[];
  ratings: Ratings;
  /** What each aspect scored on the earlier version, where it was scored. */
  reference?: Readonly<Record<string, ReferenceRating>>;
  onRate: (aspect: string, value: number | null) => void;
  onClear: () => void;
  onClose: () => void;
}

const LOWEST = 1;
const HIGHEST = 10;
/** Where an unrated slider rests when no earlier version was scored. It is not a score until the operator moves or presses it. */
const RESTING = 5;

/**
 * A score out of ten for the whole book and for any aspect of it. Only the
 * sliders the operator touches are sent; the rest stay unrated. Where an
 * earlier version was scored, the slider rests on that score and keeps a
 * notch there, so a new score is given in relation to the last one.
 */
export function RatingsPanel({ id, aspects, ratings, reference = {}, onRate, onClear, onClose }: RatingsPanelProps) {
  const { t } = useTranslation();
  const rated = Object.keys(ratings).length;
  return (
    <div id={id} className="ratings-panel" role="group" aria-label={t(strings.feedback.ratingsHeading)} data-testid={selectors.feedback.ratingsPanel}>
      <div className="ratings-head">
        <p className="ratings-title">{t(strings.feedback.ratingsHeading)}</p>
        <p className="ratings-note">{t(strings.feedback.ratingsNote)}</p>
        <div className="ratings-head-actions">
          {rated > 0 && <Button shape="square" variant="ghost" size="xs" onClick={onClear}>{t(strings.feedback.ratingsClear)}</Button>}
          <Button shape="square" variant="secondary" size="xs" onClick={onClose}>{t(strings.feedback.ratingsDone)}</Button>
        </div>
      </div>
      <ul className="ratings-rows">
        {aspects.map((aspect) => {
          const value = ratings[aspect.id];
          const set = value !== undefined;
          const earlier = reference[aspect.id];
          return (
            <li key={aspect.id} className="rating-row" data-set={set} data-referenced={earlier !== undefined}>
              <span className="rating-label" id={`${id}-${aspect.id}`}>{aspect.label}</span>
              <Slider
                className="rating-slider"
                aria-labelledby={`${id}-${aspect.id}`}
                min={LOWEST}
                max={HIGHEST}
                step={1}
                showValue="none"
                value={value ?? earlier?.value ?? RESTING}
                defaultMarker={earlier?.value}
                formatValue={(score) => (set ? t(strings.concepts.ratingOutOfTen, { rating: score }) : t(strings.feedback.ratingUnset))}
                onChange={(score) => { onRate(aspect.id, score); }}
                onChangeCommit={(score) => { onRate(aspect.id, score); }}
                testId={selectors.feedback.ratingSlider({ aspect: aspect.id })}
              />
              <span className="rating-value" aria-hidden="true">{set ? value : "–"}</span>
              <IconButton
                className="rating-clear"
                surface="ghost"
                size="sm"
                aria-label={t(strings.feedback.ratingClear, { aspect: aspect.label })}
                disabled={!set}
                onClick={() => { onRate(aspect.id, null); }}
              >
                <X aria-hidden="true" />
              </IconButton>
              {earlier && (
                <span className="rating-reference" data-testid={selectors.feedback.ratingReference({ aspect: aspect.id })}>
                  <AssessorMark assessor={earlier.assessor} />
                  {t(strings.feedback.ratingReference, {
                    version: earlier.version ? t(strings.concepts.versionShort, { version: versionNumber(earlier.version) }) : t(strings.feedback.earlierVersion),
                    rating: earlier.value,
                  })}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </div>
  );
}
