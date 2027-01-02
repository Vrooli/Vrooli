import { SetupStanding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useApi } from "../api/context";
import { t } from "../i18n";
import type { GuardSetting } from "../lib/guards";
import { refusal, useChange } from "./useChange";
import { useKey, useRefresh, useReview } from "./useLibrary";
import { useNotice } from "./useNotice";

const PAST_PAGE = 20;
/** Practising takes minutes. */
const PRACTICE_MS = 5_000;

export function useSetup(enabled = true) {
  const { setup } = useApi();
  return useQuery({ enabled, queryKey: useKey("setup"), queryFn: ({ signal }) => setup.get({ signal }) });
}

export function useWants() {
  const { setup } = useApi();
  const query = useQuery({
    queryKey: useKey("wants"),
    queryFn: ({ signal }) => setup.wants({ signal }),
    refetchInterval: ({ state }) => state.data?.site?.refreshing ? 1_000 : false,
  });
  const current = query.error ? undefined : query.data;
  return { ...query, data: current?.wants, site: current?.site };
}

/** The plan of a first day. It runs out, so it is asked again before that. */
export function useSetupPlan(wants: string[], rules: Record<string, string>) {
  const { setup } = useApi();
  return useReview(useKey("setup plan", wants, rules), (signal) => setup.plan(wants, rules, { signal }));
}

export function useGuards(enabled = true) {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("guards"), queryFn: ({ signal }) => setup.guards({ signal }), enabled });
}

export function useManaged() {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("managed"), queryFn: ({ signal }) => setup.managed({ signal }) });
}

/** Read-only optional desktop availability for this computer. Never starts a review or change. */
export function useCompanionChoice() {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("companion choice"), queryFn: ({ signal }) => setup.companionChoice({ signal }), staleTime: 0 });
}

export function useFullSetup() {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("full setup"), queryFn: ({ signal }) => setup.fullSetup({ signal }) });
}

export function useRecovery() {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("recovery"), queryFn: ({ signal }) => setup.recovery({ signal }), refetchInterval: ({ state: { data } }) => (data?.practiceRunning ? PRACTICE_MS : false) });
}

export function useLeaving() {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("leaving"), queryFn: ({ signal }) => setup.leaving({ signal }) });
}

export function useTakenSetup() {
  const { setup } = useApi();
  return useQuery({ queryKey: useKey("taken"), queryFn: ({ signal }) => setup.take({ signal }) });
}

/** What was changed here, newest first. */
export function useChangesMade(enabled = true) {
  const api = useApi();
  return useInfiniteQuery({
    queryKey: useKey("past"),
    queryFn: ({ signal, pageParam }) => api.past(PAST_PAGE, pageParam, { signal }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextPageToken || undefined,
    enabled,
  });
}

/** The change that stopped half way because somebody closed the window or the power went. */
export function useUnfinished() {
  const { data: setup } = useSetup();
  const { following } = useChange();
  const interrupted = setup?.standing === SetupStanding.INTERRUPTED && !following;
  const { data } = useChangesMade(interrupted);
  return interrupted ? data?.pages[0]?.changes.find((one) => !one.finished) : undefined;
}

export function usePractice() {
  const { setup } = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  return async (): Promise<void> => {
    try {
      say({ text: t((await setup.practise()) ? "recovery.didStart" : "recovery.didNotStart") });
    } catch (error) {
      say(refusal(error));
    }
    await refresh();
  };
}

/** One setting of a change to the computer. It can be put back for as long as the notice is there. */
export function useSetGuard() {
  const { setup } = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  const [busy, setBusy] = useState(false);
  const set = async (guard: string, { key, value: before }: Pick<GuardSetting, "key" | "value">, value: string | number | boolean, back = false): Promise<void> => {
    setBusy(true);
    try {
      await setup.setGuard(guard, key, value);
      say({ text: t(back ? "change.undone" : "guards.didSet"), undo: back || before === undefined ? undefined : () => { void set(guard, { key, value }, before, true); } });
      await refresh();
    } catch (error) {
      say(refusal(error));
    } finally {
      setBusy(false);
    }
  };
  return { busy, set };
}
