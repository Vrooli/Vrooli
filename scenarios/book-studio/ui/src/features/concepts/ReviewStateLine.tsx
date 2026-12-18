import type { ConceptSummary, ReviewState } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

type DisplayState = ReviewState | "book";

// Literal references so the strings lint can see every catalog key in use.
const STATE_LABEL: Record<DisplayState, (typeof strings.concepts.state)[DisplayState]> = {
  awaiting: strings.concepts.state.awaiting,
  attention: strings.concepts.state.attention,
  reviewed: strings.concepts.state.reviewed,
  none: strings.concepts.state.none,
  book: strings.concepts.state.book,
};

/**
 * Where a concept stands, as one dot and a word, followed by the counts that
 * explain it. A finished book reads as a book even while feedback is open.
 */
export function ReviewStateLine({ concept }: { concept: Pick<ConceptSummary, "stage" | "review"> }) {
  const { t } = useTranslation();
  const review = concept.review;
  const state: DisplayState = concept.stage === "book" && review.state !== "awaiting" && review.state !== "attention"
    ? "book"
    : review.state;
  const facts = [
    review.rating === null ? null : t(strings.concepts.ratingOutOfTen, { rating: review.rating }),
    review.open_findings > 0 ? t(strings.concepts.openFeedback, { count: review.open_findings }) : null,
    review.open_flags > 0 ? t(strings.concepts.openFlags, { count: review.open_flags }) : null,
  ].filter(Boolean);

  return (
    <span className="state-line" data-state={state}>
      <span className="state-dot" aria-hidden="true" />
      <span>{t(STATE_LABEL[state])}</span>
      {facts.length > 0 && <span className="state-facts">{facts.join(" · ")}</span>}
    </span>
  );
}
