import {
  useMutation as useReactMutation,
  useQuery as useReactQuery,
  type DefaultError,
  type QueryKey,
  type UseMutationOptions,
  type UseQueryOptions,
} from "@tanstack/react-query";
import type { ReactQueryFailureMeta } from "./errors";

/** React Query reads must carry an operation label for the shared failure logger. */
export function useActionQuery<
  TQueryFnData = unknown,
  TError = DefaultError,
  TData = TQueryFnData,
  TQueryKey extends QueryKey = QueryKey,
>(options: UseQueryOptions<TQueryFnData, TError, TData, TQueryKey> & { meta: ReactQueryFailureMeta }) {
  return useReactQuery(options);
}

/** React Query mutations must carry an operation label for the shared failure logger. */
export function useActionMutation<
  TData = unknown,
  TError = DefaultError,
  TVariables = void,
  TContext = unknown,
>(options: UseMutationOptions<TData, TError, TVariables, TContext> & { meta: ReactQueryFailureMeta }) {
  return useReactMutation(options);
}
