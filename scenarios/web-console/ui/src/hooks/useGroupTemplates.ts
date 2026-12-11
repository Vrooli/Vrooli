import { useQueryClient } from "@tanstack/react-query";
import { useActionQuery, useActionMutation } from "../lib/actionQueries";
import { deleteGroupTemplate, listGroupTemplates, upsertGroupTemplate, type GroupTemplateDTO } from "../api/grouptemplates";
import { toQueryErrorInfo } from "../lib/errors";

export const GROUP_TEMPLATES_QUERY_KEY = ["workspace", "group-templates"] as const;
export const GROUP_TEMPLATES_QUERY = {
  queryKey: GROUP_TEMPLATES_QUERY_KEY,
  queryFn: listGroupTemplates,
  staleTime: 30_000,
  meta: { operation: "workspace.group_templates.list" },
} as const;

/** One cached list and one failure record shared by settings and the launcher. */
export function useGroupTemplates(enabled = true) {
  const query = useActionQuery({
    ...GROUP_TEMPLATES_QUERY,
    enabled,
  });

  return {
    templates: query.data ?? [],
    status: query.isPending ? "loading" : query.data !== undefined ? "ready" : "idle",
    failure: query.error ? toQueryErrorInfo(query.error) : null,
    refresh: query.refetch,
  } as const;
}

/** Keep shared consumers in sync from write responses instead of a follow-up read. */
export function useGroupTemplateMutations() {
  const queryClient = useQueryClient();
  const cancelListRead = () => queryClient.cancelQueries({ queryKey: GROUP_TEMPLATES_QUERY_KEY });

  const upsert = useActionMutation({
    mutationFn: upsertGroupTemplate,
    onMutate: cancelListRead,
    meta: { operation: "workspace.group_templates.upsert" },
    onSuccess: (saved) => queryClient.setQueryData<GroupTemplateDTO[]>(GROUP_TEMPLATES_QUERY_KEY, (current) => {
      if (!current) return current;
      return current.some((template) => template.id === saved.id)
        ? current.map((template) => template.id === saved.id ? saved : template)
        : [...current, saved];
    }),
  });
  const remove = useActionMutation({
    mutationFn: deleteGroupTemplate,
    onMutate: cancelListRead,
    meta: { operation: "workspace.group_templates.delete" },
    onSuccess: (_result, id) => queryClient.setQueryData<GroupTemplateDTO[]>(GROUP_TEMPLATES_QUERY_KEY, (current) =>
      current?.filter((template) => template.id !== id),
    ),
  });

  return { upsert, remove } as const;
}
