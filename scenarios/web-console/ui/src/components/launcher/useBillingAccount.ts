import { useEffect, useState } from "react";
import { useBusinessAccountUsage, useBusinessAccounts } from "../../hooks/useBusinessAccountData";

/** The accounts a metered Vrooli-credits launch may bill, and the chosen one's remaining credits. */
export function useBillingAccount(enabled: boolean, accountId: string, setAccountId: (id: string) => void, ownerDefaultMaxCredits?: number) {
  const accountsQuery = useBusinessAccounts(enabled);
  const accounts = accountsQuery.data;
  const accountsLoading = enabled && accountsQuery.isFetching;
  const accountsFailed = enabled && accountsQuery.isError;
  const [maxCredits, setMaxCredits] = useState(5000);
  const selectedAccountAvailable = accounts.some((account) => account.id === accountId);
  const usageQuery = useBusinessAccountUsage(accountId, enabled && selectedAccountAvailable);
  const usageLoading = enabled && Boolean(accountId) && usageQuery.isFetching;
  const usageFailed = enabled && selectedAccountAvailable && usageQuery.isError;

  useEffect(() => {
    if (enabled && typeof ownerDefaultMaxCredits === "number" && Number.isFinite(ownerDefaultMaxCredits) && ownerDefaultMaxCredits > 0) {
      setMaxCredits(ownerDefaultMaxCredits);
    }
  }, [enabled, ownerDefaultMaxCredits]);

  useEffect(() => {
    if (!enabled) {
      setAccountId("");
      return;
    }
    if (accountsQuery.isSuccess && !accountsQuery.isFetching && !accounts.some((account) => account.id === accountId)) {
      setAccountId(accounts[0]?.id ?? "");
    }
  }, [accountId, accounts, accountsQuery.isFetching, accountsQuery.isSuccess, enabled, setAccountId]);

  const usageCurrent = usageQuery.data?.business_account_id === accountId ? usageQuery.data : null;
  return {
    accounts, accountsLoading, accountsFailed, accountId, setAccountId, maxCredits, setMaxCredits, usage: usageCurrent, usageLoading, usageFailed,
    /** A paid launch cannot start until the account and its credits are known. */
    blocked: enabled && (accountsLoading || accountsFailed || !accountId || usageLoading || usageFailed || !usageCurrent
      || typeof usageCurrent.remaining.ai_credits !== "number" || usageCurrent.remaining.ai_credits === 0),
  };
}

export type BillingAccountController = ReturnType<typeof useBillingAccount>;
