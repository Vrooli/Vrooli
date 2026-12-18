import { useQueryClient } from "@tanstack/react-query";
import { useActionQuery, useActionMutation } from "../lib/actionQueries";
import { deleteHandoffRule, listHandoffRules, upsertHandoffRule, type HandoffRuleDTO } from "../api/handoffrules";
import { toQueryErrorInfo } from "../lib/errors";

export const HANDOFF_RULES_QUERY_KEY = ["workspace", "handoff-rules"] as const;

/** One cached rule list shared by the editor and message suggestions. */
export function useHandoffRules(enabled = true) {
  const query = useActionQuery({
    queryKey: HANDOFF_RULES_QUERY_KEY,
    queryFn: listHandoffRules,
    enabled,
    staleTime: 30_000,
    meta: { operation: "workspace.handoff_rules.list" },
  });

  return {
    rules: query.data ?? [],
    status: query.isPending ? "loading" : query.data !== undefined ? "ready" : "idle",
    failure: query.error ? toQueryErrorInfo(query.error) : null,
    refresh: query.refetch,
  } as const;
}

/** Apply authoritative mutation responses to the list cache without a second read. */
export function useHandoffRuleMutations() {
  const queryClient = useQueryClient();
  const cancelListRead = () => queryClient.cancelQueries({ queryKey: HANDOFF_RULES_QUERY_KEY });

  const upsert = useActionMutation({
    mutationFn: upsertHandoffRule,
    onMutate: cancelListRead,
    meta: { operation: "workspace.handoff_rules.upsert" },
    onSuccess: (saved) => queryClient.setQueryData<HandoffRuleDTO[]>(HANDOFF_RULES_QUERY_KEY, (current) => {
      if (!current) return current;
      return current.some((rule) => rule.id === saved.id)
        ? current.map((rule) => rule.id === saved.id ? saved : rule)
        : [...current, saved];
    }),
  });
  const remove = useActionMutation({
    mutationFn: deleteHandoffRule,
    onMutate: cancelListRead,
    meta: { operation: "workspace.handoff_rules.delete" },
    onSuccess: (_result, id) => queryClient.setQueryData<HandoffRuleDTO[]>(HANDOFF_RULES_QUERY_KEY, (current) =>
      current?.filter((rule) => rule.id !== id),
    ),
  });

  return { upsert, remove } as const;
}
