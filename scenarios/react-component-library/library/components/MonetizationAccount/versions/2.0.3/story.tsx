import {
  AuthSection,
  EntitlementErrorCard,
  MonetizationAccountPanel,
  UsageMeter,
  type MonetizationAccountPanelProps,
} from "./MonetizationAccount";

type PanelArgs = Omit<
  MonetizationAccountPanelProps,
  "onSignIn" | "onSignOut" | "onRefresh" | "onManageAccount" | "onComparePlans"
>;

const noop = () => undefined;

/** The account panel; its five callbacks cannot travel in args. */
export function Panel({ args }: { args: PanelArgs }) {
  return (
    <MonetizationAccountPanel
      {...args}
      onSignIn={noop}
      onSignOut={noop}
      onRefresh={noop}
      onManageAccount={noop}
      onComparePlans={noop}
    />
  );
}

/** The signed-out account action, with handlers it needs but args cannot hold. */
export function SignedOut() {
  return <AuthSection signedIn={false} onSignIn={noop} onSignOut={noop} />;
}

export function Usage({ args }: { args: { used: number; limit: number } }) {
  return <UsageMeter {...args} />;
}

export function EntitlementError({
  args,
}: {
  args: { errorType: string; plan?: string; creditsUsed?: number; creditsLimit?: number };
}) {
  return <EntitlementErrorCard {...args} />;
}
