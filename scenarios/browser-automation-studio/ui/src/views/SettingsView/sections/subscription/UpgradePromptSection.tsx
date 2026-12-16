import { UpgradePrompt } from '@vrooli/react-component-library/MonetizationAccount/2';
import { useEntitlementStore } from '@stores/entitlementStore';
import { LANDING_PAGE_URL } from '@shared/upgradeDestination';

/** BAS adapter for the RCL upgrade primitive; plan decisions stay in the signed lease. */
export function UpgradePromptSection() {
  const { status } = useEntitlementStore();
  if (status?.tier === 'studio' || status?.tier === 'business') return null;

  const checkoutUrl = new URL('/checkout', LANDING_PAGE_URL);
  checkoutUrl.searchParams.set('plan', 'pro');

  return (
    <UpgradePrompt
      feature="BAS premium features"
      requiredPlan="pro"
      href={checkoutUrl.toString()}
    />
  );
}

export default UpgradePromptSection;
