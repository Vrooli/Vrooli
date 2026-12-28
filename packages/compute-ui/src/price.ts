import type { Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Money } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import type { Say } from './computer.js';
import { amountOf } from './format.js';

const costs = (money: Money | undefined): money is Money => money !== undefined && amountOf(money) > 0;

/**
 * The most a yes to this review can cost. A button that agrees to money names
 * this and never the expected price, because this is what the person allows.
 * Undefined when it costs nothing more, and for a monthly price, which has no end.
 */
export function agreedMost(review: Review | undefined): Money | undefined {
  if (!costs(review?.atMost)) return undefined;
  // A rent prices its first computer and the later rounds apart. One press agrees to all of them.
  const later = review.change?.action.case === 'rent' ? review.rounds?.atMost : undefined;
  return later ? { ...review.atMost, micros: review.atMost.micros + later.micros } : review.atMost;
}

/** The monthly price a yes agrees to, for something without an end. */
export const agreedMonthly = (review: Review | undefined): Money | undefined =>
  (review && !costs(review.atMost) && costs(review.monthly) ? review.monthly : undefined);

/** What it adds: the expected price beside the most, or only the most when they are the same. Empty when it adds nothing. */
export function addsLine(review: Review | undefined, { f, w }: Pick<Say, 'f' | 'w'>): string {
  const most = agreedMost(review);
  if (!most) return '';
  return costs(review?.about) && review.about.micros < most.micros ? w.price.aboutMostMore(f.money(review.about), f.money(most)) : w.plan.atMost(f.money(most));
}
