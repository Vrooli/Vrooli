import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";
export type Pending = {
  app: string;
  count: number;
  refunds: number;
  refusals: number;
  due?: string;
};
export function usePendingMessages() {
  return useQuery({
    queryKey: ["inbox", "pending"],
    queryFn: () => request<Pending[]>("business/people/pending"),
    select: (items) => items.filter((item) => item.count > 0),
    refetchInterval: 45000,
  });
}
