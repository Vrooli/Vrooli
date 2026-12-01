/**
 * @libraryId react-component-library:EntitlementErrorCard
 * @displayName EntitlementErrorCard
 * @description An explicit recovery-oriented entitlement error surface.
 * @version 1.0.8
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
/** @vrooliComponentSource react-component-library:EntitlementErrorCard */
import { EntitlementErrorCard as BaseEntitlementErrorCard } from "@vrooli/react-component-library/MonetizationAccount/2";
import type { ComponentProps } from "react";
/** Every prop the monetization surface takes: error type, title, message, plan, credits, reset date and the manage action. */
export type EntitlementErrorCardProps = ComponentProps<typeof BaseEntitlementErrorCard>;
export const EntitlementErrorCard = withClassName(function EntitlementErrorCard(
  props: EntitlementErrorCardProps,
) {
  return <BaseEntitlementErrorCard data-testid="monetization.entitlement-error-card" {...props} />;
});
