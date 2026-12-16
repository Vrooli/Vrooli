import { useEffect, useRef, useState } from "react";
import { useBusinessAccountUsage, useBusinessAccounts } from "../../hooks/useBusinessAccountData";

/** The accounts a metered Vrooli-credits launch may bill, and the chosen one's remaining credits. */
export function useBillingAccount(enabled: boolean, accountId: string, setAccountId: (id: string) => void, ownerDefaultMaxCredits?: number, capOptions?: readonly number[]) {
  const accountsQuery = useBusinessAccounts(enabled);
  const accounts = accountsQuery.data;
  const accountsLoading = enabled && accountsQuery.isFetching;
  const accountsFailed = enabled && accountsQuery.isError;
  const hadSelection = useRef(false);
  // A catalog refresh temporarily removes the default. Never widen an
  // operator-selected cap when the new policy arrives.
  const [chosenCap, setMaxCredits] = useState<number>();
  const maxCredits = chosenCap ?? ownerDefaultMaxCredits ?? 5000;
  const invalidCap = capOptions !== undefined && !capOptions.includes(maxCredits);
  const selectedAccountAvailable = accounts.some((account) => account.id === accountId);
  const usageQuery = useBusinessAccountUsage(accountId, enabled && selectedAccountAvailable);
  const usageLoading = enabled && Boolean(accountId) && usageQuery.isFetching;
  const usageFailed = enabled && selectedAccountAvailable && usageQuery.isError;

  useEffect(() => {
    if (!enabled) {
      setMaxCredits(undefined);
      hadSelection.current = false;
      setAccountId("");
      return;
    }
    // Default only the first selection. A membership change must never
    // silently transfer a paid launch to another account.
    if (accountId) hadSelection.current = true;
    if (!accountsQuery.isSuccess || accountsQuery.isFetching) return;
    if (accountId && !selectedAccountAvailable) setAccountId("");
    else if (!hadSelection.current && accounts[0]) setAccountId(accounts[0].id);
  }, [accountId, accounts, accountsQuery.isFetching, accountsQuery.isSuccess, enabled, selectedAccountAvailable, setAccountId]);

  const usageCurrent = selectedAccountAvailable && usageQuery.data?.business_account_id === accountId ? usageQuery.data : null;
  const remaining = usageCurrent?.remaining.ai_credits;
  return {
    accounts, accountsLoading, accountsFailed, accountId, setAccountId, invalidCap, maxCredits, setMaxCredits, usage: usageCurrent, usageLoading, usageFailed,
    /** A paid launch cannot start until the account and its credits are known. */
    blocked: !enabled || invalidCap || accountsLoading || accountsFailed || !accountId || usageLoading || usageFailed || !usageCurrent
      || !Number.isFinite(remaining) || remaining === 0,
  };
}

export type BillingAccountController = ReturnType<typeof useBillingAccount>;
