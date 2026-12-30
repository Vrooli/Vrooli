import { useQuery, useQueryClient } from "@tanstack/react-query";
import { AskState, type ComputerCard, JoinState, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useCallback, useState } from "react";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { levelWord } from "../lib/computers";
import { refusal } from "./useChange";
import { COMPUTERS_LIST_KEY } from "./useComputersLive";
import { useMayChangeHere } from "./useLibrary";
import { useNotice } from "./useNotice";
import { usePicture } from "./usePicture";

const COMPUTERS = "computers";
const LIST_MS = 60_000;
const KNOCK_MS = 4_000;
const FOLLOW_MS = 2_000;
const MOVE_MS = 1_000;

export function useComputers() {
  const { computers } = useApi();
  return useQuery({ queryKey: COMPUTERS_LIST_KEY, queryFn: ({ signal }) => computers.list({ signal }), staleTime: LIST_MS, refetchInterval: LIST_MS });
}

/** The cards alone, for a screen that only wants a name or a choice. */
export const useCards = (): ComputerCard[] => useComputers().data?.computers ?? [];

/** Computers that ask to join. Looked at often, because somebody waits at the other one. */
export function useKnocks() {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "knocks"], queryFn: ({ signal }) => computers.knocks({ signal }), staleTime: 0, refetchInterval: KNOCK_MS });
}

export function useWaiting(target: string, enabled = true) {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "waiting", target], queryFn: ({ signal }) => computers.waiting(target, { signal }), enabled });
}

export function useNearby() {
  const { computers } = useApi();
  const local = useComputers();
  const enabled = local.data?.canDiscover === true && !local.data.unavailable;
  const nearby = useQuery({ queryKey: [COMPUTERS, "nearby"], queryFn: ({ signal }) => computers.nearby({ signal }), enabled, staleTime: 0, refetchInterval: KNOCK_MS });
  // A disabled query can still have a cached answer from another visit.
  return enabled ? nearby : { data: local.data ? [] : undefined, error: local.error, refetch: local.refetch };
}

/** One invitation join, followed until it is decided or stops. */
export function useJoin(joinId: string) {
  const { computers } = useApi();
  return useQuery({
    queryKey: [COMPUTERS, "join", joinId], queryFn: ({ signal }) => computers.getJoin(joinId, { signal }), enabled: joinId !== "", staleTime: 0,
    refetchInterval: ({ state: { data, error } }) => (error || (data && data.state !== JoinState.WAITING) ? false : FOLLOW_MS),
  });
}

/** Something a person at another computer has to say yes to. */
export function useAsked(askId: string) {
  const { computers } = useApi();
  return useQuery({
    queryKey: [COMPUTERS, "ask", askId], queryFn: ({ signal }) => computers.ask(askId, { signal }), enabled: askId !== "", staleTime: 0,
    refetchInterval: ({ state: { data } }) => (data && data.state !== AskState.WAITING ? false : FOLLOW_MS),
  });
}

export function usePlanBring(from: string) {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "plan bring", from], queryFn: ({ signal }) => computers.planBring(from, { signal }), enabled: from !== "", staleTime: 0, gcTime: 0 });
}

/** The house that comes, or came last. Followed while something of it is on its way. */
export function useBring() {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "bring"], queryFn: ({ signal }) => computers.bring({ signal }), staleTime: 0, refetchInterval: ({ state: { data } }) => (!data?.bringId || data.finished ? false : data.stopped ? FOLLOW_MS * 5 : FOLLOW_MS) });
}

export function usePlanMove(appId: string, from: string, to: string) {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "plan move", appId, from, to], queryFn: ({ signal }) => computers.planMove(appId, from, to, { signal }), enabled: to !== "", staleTime: 0, gcTime: 0 });
}

export function useMove(moveId: string) {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "move", moveId], queryFn: ({ signal }) => computers.move(moveId, { signal }), staleTime: 0, refetchInterval: ({ state: { data } }) => (data?.finished ? false : MOVE_MS) });
}

/** A rented computer on its way out. Followed until its provider says that it is gone. */
export function useGivenBack(target: string) {
  const { computers } = useApi();
  return useQuery({ queryKey: [COMPUTERS, "given back", target], queryFn: ({ signal }) => computers.giveBack(target, "", { signal }), staleTime: 0, refetchInterval: ({ state: { data } }) => (data?.providerConfirmed ? false : FOLLOW_MS) });
}

/** Doing one thing with a computer. A no is said in its own words, and what is shown is asked again. */
/** What is done about whole computers. Every button for it is off while one is done, and where a person may only look. */
export function useComputerWork() {
  const { computers } = useApi();
  const client = useQueryClient();
  const say = useNotice();
  const mayChange = useMayChangeHere();
  const [busy, setBusy] = useState(false);
  const during = async <T>(work: (api: typeof computers) => Promise<T>): Promise<T | undefined> => {
    setBusy(true);
    try {
      return await work(computers);
    } catch (error) {
      say(refusal(error));
      return undefined;
    } finally {
      await client.invalidateQueries({ queryKey: [COMPUTERS] });
      setBusy(false);
    }
  };
  return { off: busy || !mayChange, during };
}

/** A limit that is set and lifted from here, at once, and can be undone. */
export function useLimit({ target, name, level }: Pick<ComputerCard, "target" | "name" | "level">) {
  const { off, during } = useComputerWork();
  const client = useQueryClient();
  const say = useNotice();
  const change = (next: Level, before?: Level): void => {
    void during(async (api) => {
      await api.setLevel(target, next);
      say({ text: before === undefined ? t("change.undone") : t(next === Level.ANYTHING ? "limit.lifted" : "limit.set", { name, level: levelWord(next) }), undo: before === undefined ? undefined : () => { change(before); } });
      // What its own screens let you do has changed too.
      await client.invalidateQueries();
    });
  };
  return { off, set: (next: Level) => { if (next !== level) change(next, level); } };
}

/** Flies to another computer's island before its house is shown. Without the picture there is nothing to wait for. */
export function useTravel(): (target: string) => Promise<void> {
  const { world, scene } = usePicture();
  const onStreet = scene.view?.at === "street";
  return useCallback(async (target) => {
    if (world && onStreet) await world.travel(target).catch(() => undefined);
  }, [world, onStreet]);
}
