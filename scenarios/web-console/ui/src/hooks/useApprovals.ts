import { useEffect } from "react";
import { useActionQuery } from "../lib/actionQueries";
import { listApprovals, type ApprovalDecision } from "../api/approvals";
import { useApprovalsStore } from "../stores/useApprovalsStore";
import { toQueryErrorInfo } from "../lib/errors";

// The workspace polls one pending queue for the inbox, badges and conversations.
// History has its own cache entry and must never replace the pending snapshot.
export function useApprovals(options?: { openOnly?: boolean; enabled?: boolean }) {
  const openOnly = options?.openOnly ?? true;
  const enabled = options?.enabled ?? true;
  const setDecisions = useApprovalsStore((s) => s.setDecisions);

  const query = useActionQuery<ApprovalDecision[]>({
    queryKey: ["approvals", openOnly],
    queryFn: () => listApprovals(openOnly, 100),
    refetchInterval: openOnly ? 15_000 : 30_000,
    enabled,
    meta: { operation: "approvals.list", context: { open_only: openOnly } },
  });

  // Keep the badge/banner count honest from whichever fetch is the pending one.
  useEffect(() => {
    if (openOnly && query.data) {
      setDecisions(query.data);
    }
  }, [openOnly, query.data, setDecisions]);

  return {
    ...query,
    failureInfo: query.error ? toQueryErrorInfo(query.error) : null,
  };
}

export function useApprovalsBadgePoll(enabled = true) {
  return useApprovals({ enabled });
}
