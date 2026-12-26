# Horizon account composition

Web Console uses released RCL Button 2, Tabs 1, Inline 1 and Stack 1. The host supplies BottomSheet 1 and MonetizationAccount 2. This directory has no Web Console imports, network clients, routing or storage. It can be used intact in another React scenario with these RCL exports and lucide-react. Keep the CSS, font and two responsive images beside the components.

```tsx
import { AccountEntry, AccountSurface } from "./horizon/AccountSurface";
import { PlanOptions } from "./horizon/PlanOptions";
import { MonetizationAccountPanel } from "@vrooli/react-component-library/MonetizationAccount/2";

<AccountEntry description={accessExplanation} busy={pending}
  onSignIn={signIn} onManage={manageBilling} onCompare={showPlans}>
  {authError}
</AccountEntry>

<AccountSurface title="Your account" compact>
  <MonetizationAccountPanel {...subscription} />
</AccountSurface>

<PlanOptions appName={productName} localAccess={localAccessCopy} plans={catalogQuery} reviewUrl={pricingPage} reviewLabel="Review plans on Vrooli" />
```

Render the entry or connected surface according to verified session state. Pass only supported actions. Omit web billing callbacks for store distributions and supply the store management link as a child. Away from the computer (a phone on the tunnel) the entry connects the machine by hosted approval (`account:connect`, bound to a live workspace the person owns); the same machine session then backs the connected surface. The catalog query supplies recurring prices in minor units for two-decimal currencies and monthly credits in display units. The host owns checkout and return handling.

Web Console exercises these bindings with account-section.test.tsx and settings-modal.test.tsx; account-section.test.tsx also covers connecting this computer from another device (approval, resume after reload, focus and unsafe links). The browser journey is tests/e2e/hosted-account.sh. At 320 and 390 pixels open Settings, scroll to Account, enter it and verify the heading is visible without scrolling. Compare monthly and annual plans, close the sheet and check the original workspace is intact.

Use `packages/monetization-go/pricing.Options(appKey, overview)` on the server with LPBS PricingService.GetPricing. Use the same app and bundle keys as the entitlement journey. LPBS owns all amounts and coverage. A single matching app_entitlements key means app-only, multiple matching grants mean an optional bundle, and absent declarations stay under other plans. Never infer coverage from names like Solo. The exact production review path leads to LPBS checkout review. Test offers never link to a production price ID.

To verify the running source, run `TEST_LPBS_PRICING_URL=http://127.0.0.1:$(vrooli scenario port landing-page-business-suite API_PORT) go test . -run TestSubscriptionOptionsFromLPBS -v -count=1` from web-console/api.
