import { useState } from "react";
import { useCompute, useOffers, useReview, toDate } from "@vrooli/compute-ui";
import type {
  Offer,
  Review,
} from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { Item, Jump } from "./Shared";

// Never put writing, sample IDs, credentials or a task in a price request.
// Each review has one bounded term with no repeats or file retention.
function matches(review: Review, offer: Offer, hours: number, now: Date) {
  const rent = review.change?.action;
  return (
    rent?.case === "rent" &&
    !!review.digest.trim() &&
    !review.change?.computerId &&
    rent.value.name === "Prose Studio" &&
    review.files?.what === "erase" &&
    rent.value.offerId === offer.id &&
    rent.value.term.case === "duration" &&
    rent.value.term.value.seconds === BigInt(hours * 3600) &&
    rent.value.term.value.nanos === 0 &&
    rent.value.copyFiles === false &&
    !rent.value.rounds.length &&
    !rent.value.startAt &&
    !review.rounds &&
    review.atMost &&
    offer.atMost &&
    /^[A-Z]{3}$/.test(review.atMost.currency) &&
    review.atMost.currency === offer.atMost.currency &&
    review.atMost.micros === offer.atMost.micros &&
    review.atMost.micros > 0n &&
    review.expiresAt &&
    toDate(review.expiresAt) > now &&
    review.latestEndAt &&
    review.endsAt &&
    toDate(review.endsAt) > now &&
    toDate(review.latestEndAt) >= toDate(review.endsAt)
  );
}
export function Quote() {
  const { t } = useTranslation(),
    s = strings.studioSettings;
  const { f, now } = useCompute();
  const [hours, setHours] = useState(1);
  const [selected, select] = useState("");
  const duration = { seconds: BigInt(hours * 3600) };
  const offers = useOffers({
    duration,
    need: { gpuMemoryBytes: 1n },
    includeUnconnected: true,
  });
  const inventory =
    offers.isPlaceholderData || offers.error ? [] : (offers.data?.offers ?? []);
  const offer = inventory.find((o) => o.id === selected);
  const result = useReview(
    offer
      ? {
          action: {
            case: "rent",
            value: {
              offerId: offer.id,
              name: "Prose Studio",
              copyFiles: false,
              term: { case: "duration", value: duration },
            },
          },
        }
      : undefined,
  );
  const review = result.data;
  return (
    <div className="st-form">
      <p className="st-note">{t(s.quoteScope)}</p>
      <div className="st-cols">
        <label>
          {t(s.timeLimit)}
          <select
            value={hours}
            onChange={(e) => {
              select("");
              setHours(Number(e.target.value));
            }}
          >
            {[1, 2, 4, 8].map((n) => (
              <option key={n} value={n}>
                {f.span(n * 3600000)}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t(s.destination)}
          <select
            value={selected}
            onChange={(e) => select(e.target.value)}
            disabled={offers.isFetching || !inventory.length}
          >
            <option value="">
              {offers.isFetching
                ? t(s.checking)
                : inventory.length
                  ? t(s.chooseAComputer)
                  : t(s.unavailable)}
            </option>
            {inventory.map((o) => (
              <option key={o.id} value={o.id}>
                {o.providerName} · {o.regionName || o.region} ·{" "}
                {o.name || o.size}
                {o.atMost ? " · " + f.money(o.atMost) : ""}
              </option>
            ))}
          </select>
        </label>
      </div>
      {!offers.isFetching && !inventory.length && (
        <p role="status">
          {t(s.noOffers)}{" "}
          <button className="link" onClick={() => void offers.refetch()}>
            {t(s.retry)}
          </button>
        </p>
      )}
      {offer &&
        (result.isFetching ? (
          <p role="status">{t(s.checking)}</p>
        ) : result.error || !review ? (
          <p role="alert">{t(s.unavailable)}</p>
        ) : review.gate ? (
          <p role="status">{review.gateReason || t(s.unavailable)}</p>
        ) : matches(review, offer, hours, now) &&
          review.atMost &&
          review.latestEndAt &&
          review.expiresAt ? (
          <div role="status">
            <Item
              name={t(s.providerMaximum)}
              hint={
                offer.providerName + " · " + (offer.regionName || offer.region)
              }
            >
              {f.money(review.atMost)} · {review.atMost.currency}
            </Item>
            <Item
              name={t(s.latestEnd)}
              hint={t(s.quoteExpires) + " " + f.when(review.expiresAt)}
            >
              {f.when(review.latestEndAt)}
            </Item>
            <Item name={t(s.noDebit)} hint={t(s.noApproval)}>
              <Jump to="credits">{t(s.credits)}</Jump>
            </Item>
          </div>
        ) : (
          <p role="alert">
            {t(s.quoteChanged)}{" "}
            <button
              className="link"
              onClick={() => {
                select("");
                void offers.refetch();
              }}
            >
              {t(s.retry)}
            </button>
          </p>
        ))}
    </div>
  );
}
