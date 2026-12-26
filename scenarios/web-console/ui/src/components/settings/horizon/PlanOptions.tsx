import { AccountSurface } from "./AccountSurface";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";

export interface SubscriptionOption {
  scope?: "app" | "bundle" | "catalog";
  appCount?: number;
  reviewPath?: string;
  reviewOrigin?: string;
  testMode?: boolean;
  tier: string;
  name: string;
  period: "month" | "year";
  currency: string;
  cents: number;
  monthlyCredits: number;
  creditLabel: string;
  intro: boolean;
}

interface PlanOptionsProps {
  plans: {
    data?: readonly SubscriptionOption[];
    isPending: boolean;
    isError: boolean;
    isFetching: boolean;
    refetch: () => unknown;
  };
  appName: string;
  localAccess: string;
  reviewUrl: string;
  reviewLabel: string;
}

function Offer({
  plan,
  reviewUrl,
}: {
  plan: SubscriptionOption;
  reviewUrl: string;
}) {
  const money = new Intl.NumberFormat(undefined, {
    style: "currency",
    currency: plan.currency,
  });
  const annual = plan.period === "year";
  const amount = plan.cents / 100;
  return (
    <div className="plan-option">
      <Stack gap="xs">
        <Inline style={{ justifyContent: "space-between" }} gap="sm">
          <strong>{plan.name}</strong>
          <span className="offer-price">
            {money.format(annual ? amount / 12 : amount)} / month
          </span>
        </Inline>
        {annual && <span>{money.format(amount)} billed yearly</span>}
        {plan.scope === "bundle" && plan.appCount && (
          <span>{plan.appCount} apps included</span>
        )}
        {plan.monthlyCredits > 0 && (
          <span>
            {plan.monthlyCredits.toLocaleString()} {plan.creditLabel} per month
          </span>
        )}
        {plan.intro && (
          <span>
            Regular price shown. Check introductory terms before subscribing.
          </span>
        )}
        {plan.reviewPath?.startsWith("/checkout?price_id=") && (
          <a
            className="account-link"
            href={new URL(plan.reviewPath, reviewUrl).href}
            target="_blank"
            rel="noopener noreferrer"
          >
            Review {plan.name}
          </a>
        )}
      </Stack>
    </div>
  );
}

export function PlanOptions({
  plans,
  appName,
  localAccess,
  reviewUrl,
  reviewLabel,
}: PlanOptionsProps) {
  const [choice, setChoice] = useState<SubscriptionOption["period"]>();
  const available = plans.isError || plans.isFetching ? [] : (plans.data ?? []);
  const source = available[0];
  const destination = source?.reviewOrigin
    ? new URL("/pricing", source.reviewOrigin).href
    : reviewUrl;
  const standalone = available.filter((p) => p.scope === "app");
  const periods = (["month", "year"] as const).filter((period) =>
    available.some((p) => p.period === period),
  );
  const preferred = standalone.length ? standalone : available;
  const selected =
    choice && periods.includes(choice)
      ? choice
      : preferred.some((p) => p.period === "month")
        ? "month"
        : (preferred[0]?.period ?? "month");
  const shown = available.filter((p) => p.period === selected);
  const app = shown.filter((p) => p.scope === "app");
  const bundles = shown.filter((p) => p.scope === "bundle");
  const catalog = shown.filter((p) => !p.scope || p.scope === "catalog");
  function cards(options: SubscriptionOption[]) {
    return options.map((plan, index) => (
      <Offer
        key={plan.reviewPath ?? index}
        plan={plan}
        reviewUrl={destination}
      />
    ));
  }
  return (
    <AccountSurface title={appName} compact>
      <p className="account-copy">{localAccess}</p>
      {source?.testMode && (
        <span className="account-state">Test catalog · No real charges</span>
      )}
      {plans.isPending || plans.isFetching ? (
        <span role="status">Checking current prices…</span>
      ) : !available.length ? (
        <>
          <span role="status">
            Current prices aren’t available here. Check the billing site for
            plans.
          </span>
          <Button variant="secondary" onClick={() => void plans.refetch()}>
            Try again
          </Button>
        </>
      ) : (
        <>
          {periods.length > 1 && (
            <Tabs
              variant="segmented"
              ariaLabel="Billing frequency"
              items={periods.map((id) => ({
                id,
                label: id === "month" ? "Monthly" : "Yearly",
              }))}
              active={selected}
              onChange={(id) => { setChoice(id === "year" ? "year" : "month"); }}
            />
          )}
          {app.length ? (
            <section className="app-offers">
              <h3>{appName} only</h3>
              {cards(app)}
            </section>
          ) : (
            <p className="plan-option">
              {standalone.length
                ? "No app-only plan for this billing period."
                : "No paid plan for " + appName + " alone is currently listed."}
            </p>
          )}
          {bundles.length > 0 && (
            <details className="more-offers">
              <summary>Include more apps</summary>
              {cards(bundles)}
            </details>
          )}
          {catalog.length > 0 && (
            <details className="more-offers">
              <summary>Other Vrooli plans</summary>
              {cards(catalog)}
            </details>
          )}
        </>
      )}
      {(!source?.testMode || source.reviewOrigin) && (
        <a
          className="account-link"
          href={destination}
          target="_blank"
          rel="noopener noreferrer"
        >
          {reviewLabel}
        </a>
      )}
    </AccountSurface>
  );
}
