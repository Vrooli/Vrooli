import { useQuery } from "@tanstack/react-query";
import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1";
import { getSubscriptionPlans } from "../../api/monetization";
import { LANDING_PAGE_URL } from "../../shared/upgradeDestination";

import { PlanOptions } from "./horizon/PlanOptions";

export default function PlanComparison({ onClose }: { onClose: () => void }) {
  const plans = useQuery({
    queryKey: ["subscription-plans"],
    queryFn: ({ signal }) => getSubscriptionPlans(signal),
    retry: false,
    staleTime: 0,
    refetchOnMount: "always",
  });
  return (
    <BottomSheet
      avoidKeyboard
      open
      title="Compare plans"
      closeLabel="Close"
      onClose={onClose}
      testId="account-plan-comparison"
    >
      <PlanOptions
        appName="Web Console"
        localAccess="Local terminals and your own provider keys are free. No subscription required."
        plans={plans}
        reviewUrl={new URL("/pricing", LANDING_PAGE_URL).href}
        reviewLabel="Review plans on Vrooli"
      />
    </BottomSheet>
  );
}
