import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { BottomSheet } from "@vrooli/react-component-library/BottomSheet/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";
import { getSubscriptionPlans, type SubscriptionOption } from "../../api/monetization";
import { LANDING_PAGE_URL } from "../../shared/upgradeDestination";

function recurringPrice(plan: SubscriptionOption) {
  return new Intl.NumberFormat(undefined, { style: "currency", currency: plan.currency,
    minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(plan.cents / 100);
}

export default function PlanComparison({onClose}: {onClose: () => void}) {
  const [choice, setChoice] = useState<SubscriptionOption["period"]>("month");
  const plans = useQuery({ queryKey:["subscription-plans"], queryFn:({signal}) => getSubscriptionPlans(signal),retry:false });
  const available = plans.isError ? [] : plans.data ?? [];
  const periods = (["month","year"] as const).filter(period => available.some(p => p.period === period));
  const selected = periods.includes(choice) ? choice : periods[0];
  return <BottomSheet open title="Compare plans" closeLabel="Close" onClose={onClose} testId="account-plan-comparison">
    <Stack gap="lg">
      {plans.isPending ? <span role="status">Checking current prices…</span> : !available.length ? <>
        <span role="status">Current prices aren’t available here. Check Vrooli for plans.</span>
        <Button variant="secondary" disabled={plans.isFetching} onClick={() => void plans.refetch()}>Try again</Button>
      </> : <>
        {periods.length > 1 && <Tabs variant="segmented" ariaLabel="Billing frequency"
          items={periods.map(id=>({id,label:id==="month"?"Monthly":"Yearly"}))}
          active={selected} onChange={id=>setChoice(id==="year"?"year":"month")} />}
        {available.filter(p => p.period === selected).map(p =>
          <Stack key={p.tier + p.name} gap="xs">
            <Inline style={{justifyContent:"space-between"}} gap="sm">
              <strong>{p.name}</strong>
              <span>{recurringPrice(p)} / {p.period}</span>
            </Inline>
            <span>{p.monthlyCredits.toLocaleString()} {p.creditLabel} per month</span>
            {p.intro && <span>Regular price shown. Check introductory terms before subscribing.</span>}
          </Stack>)}
      </>}
      <a href={new URL("/pricing",LANDING_PAGE_URL).href} target="_blank" rel="noopener noreferrer">Review plans on Vrooli</a>
    </Stack>
  </BottomSheet>;
}
