import { type QueryClient } from "@tanstack/react-query";
import { useActionQuery } from "../lib/actionQueries";
import { getBusinessAccountUsage, getBusinessAccounts, type BusinessAccount } from "../api/monetization";

const BUSINESS_ACCOUNTS_KEY = ["business-accounts"] as const;
const BUSINESS_ACCOUNT_USAGE_KEY = ["business-account-usage"] as const;
const NO_ACCOUNTS: BusinessAccount[] = [];

/** Refresh account-scoped data after the linked subscription changes. */
export async function invalidateBusinessAccountData(queryClient: QueryClient): Promise<void> {
  await Promise.all([
    queryClient.invalidateQueries({ queryKey: BUSINESS_ACCOUNTS_KEY }),
    queryClient.invalidateQueries({ queryKey: BUSINESS_ACCOUNT_USAGE_KEY }),
  ]);
}

/** Remove account-scoped data when the current identity signs out. */
export function clearBusinessAccountData(queryClient: QueryClient): void {
  queryClient.removeQueries({ queryKey: BUSINESS_ACCOUNTS_KEY });
  queryClient.removeQueries({ queryKey: BUSINESS_ACCOUNT_USAGE_KEY });
}

/** Shared cached reads for the launcher and account-usage settings card. */
export function useBusinessAccounts(enabled: boolean) {
  const query = useActionQuery({
    queryKey: BUSINESS_ACCOUNTS_KEY,
    queryFn: async () => (await getBusinessAccounts()).accounts,
    enabled,
    meta: { operation: "business_accounts.list" },
  });
  return {
    ...query,
    data: enabled && query.isSuccess && !query.isFetching ? query.data : NO_ACCOUNTS,
  };
}

export function useBusinessAccountUsage(businessAccountId: string, enabled: boolean) {
  const query = useActionQuery({
    queryKey: [...BUSINESS_ACCOUNT_USAGE_KEY, businessAccountId],
    queryFn: async () => {
      const summary = await getBusinessAccountUsage(businessAccountId);
      if (summary.business_account_id !== businessAccountId) {
        throw Object.assign(new Error("Business account usage response did not match the requested account"), {
          code: "response_mismatch",
          category: "internal" as const,
        });
      }
      return summary;
    },
    enabled: enabled && Boolean(businessAccountId),
    meta: {
      operation: "business_account_usage.get",
      context: { resource_id: businessAccountId },
    },
  });
  return { ...query, data: enabled && query.isSuccess && !query.isFetching ? query.data : undefined };
}
