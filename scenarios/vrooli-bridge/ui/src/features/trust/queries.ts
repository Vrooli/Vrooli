import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { accessClient, type ReceivedAccess } from "../../api/access";

const ACCESS_QUERY_KEY = ["trust", "access"] as const;

export function useReceivedAccessQuery() {
  return useQuery({
    queryKey: ACCESS_QUERY_KEY,
    queryFn: async (): Promise<ReceivedAccess> => accessClient.listReceivedAsks({}),
    refetchInterval: 5_000,
  });
}

export function useAnswerAskMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { id: string; allow: boolean }) => accessClient.answerReceivedAsk(input),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ACCESS_QUERY_KEY }),
  });
}

export function useSetLimitMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (level: string) => accessClient.setLimit({ level }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ACCESS_QUERY_KEY }),
  });
}
