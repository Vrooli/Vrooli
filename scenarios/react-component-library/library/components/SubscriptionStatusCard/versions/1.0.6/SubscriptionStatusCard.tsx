/**
 * @libraryId react-component-library:SubscriptionStatusCard
 * @displayName SubscriptionStatusCard
 * @description A readable account plan, status, and balance summary.
 * @version 1.0.6
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:SubscriptionStatusCard */
import { SubscriptionStatusCard as BaseSubscriptionStatusCard } from "@vrooli/react-component-library/MonetizationAccount/2";
export type SubscriptionStatusCardProps = {
  plan: string;
  status: "active" | "trialing" | "past_due" | "canceled" | "inactive";
  credits: number;
  multiplier?: number;
  label?: string;
  className?: string;
};
export const SubscriptionStatusCard = withClassName(function SubscriptionStatusCard(
  props: SubscriptionStatusCardProps,
) {
  return (
    <BaseSubscriptionStatusCard data-testid="monetization.subscription-status-card" {...props} />
  );
});
