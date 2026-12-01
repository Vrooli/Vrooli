/**
 * @libraryId react-component-library:EntitlementErrorCard
 * @displayName EntitlementErrorCard
 * @description An explicit recovery-oriented entitlement error surface.
 * @version 1.0.9
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
/** @vrooliComponentSource react-component-library:EntitlementErrorCard */
import { EntitlementErrorCard as BaseEntitlementErrorCard } from "@vrooli/react-component-library/MonetizationAccount/2";
import type { ComponentProps } from "react";
/** Every prop the monetization surface takes: error type, title, message, plan, credits, reset date and the manage action. */
export type EntitlementErrorCardProps = ComponentProps<typeof BaseEntitlementErrorCard>;
/** The base card draws unstyled text and takes no class or test id, so a long unbroken title, plan or message would run past the card; words stay whole until one is longer than the line. */
const styles = `
[data-rcl-entitlement-error-card] { overflow-wrap: break-word; }
`;

export const EntitlementErrorCard = withClassName(function EntitlementErrorCard(
  props: EntitlementErrorCardProps,
) {
  return (
    <>
      <StyleSheet
        libraryId="react-component-library:EntitlementErrorCard"
        version="1.0.9"
        css={styles}
      />
      <div data-rcl-entitlement-error-card data-testid="monetization.entitlement-error-card">
        <BaseEntitlementErrorCard {...props} />
      </div>
    </>
  );
});
