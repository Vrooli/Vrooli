import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type GetAccountResponse, type GetSupportResponse, SignInState } from "@vrooli/proto-types/vrooli-onboarding/v1/support/support_pb";
import { useCallback, useEffect, useState } from "react";
import { useApi } from "../api/context";
import { refusal } from "./useChange";
import { useMayChange } from "./useLibrary";
import { useNotice } from "./useNotice";
import { usePicture } from "./usePicture";
import { useWorld } from "./useWorld";

const SUPPORT = ["support"];
const ACCOUNT = ["account"];
const BALLOON = ["balloon"];
const FOLLOW_MS = 2_000;

export function useSupport() {
  const { support } = useApi();
  // Another app can refresh this computer's shared record while we are away.
  return useQuery({ queryKey: SUPPORT, queryFn: ({ signal }) => support.support({ signal }), refetchOnWindowFocus: "always" });
}

export function useAccount() {
  const { support } = useApi();
  return useQuery({ queryKey: ACCOUNT, queryFn: ({ signal }) => support.account({ signal }) });
}

/** One started sign-in, followed until somebody answered it on the website. */
export function useSignIn(attemptId: string) {
  const { support } = useApi();
  return useQuery({
    queryKey: [...ACCOUNT, "attempt", attemptId], queryFn: ({ signal }) => support.signIn(attemptId, { signal }), enabled: attemptId !== "", staleTime: 0, gcTime: 0,
    refetchInterval: ({ state: { data } }) => (data === undefined || data === SignInState.WAITING ? FOLLOW_MS : false),
  });
}

/** Everything about the account that changes something. */
export function useAccountWork() {
  const { support } = useApi();
  const client = useQueryClient();
  const say = useNotice();
  const [busy, setBusy] = useState(false);

  const during = async <T>(work: () => Promise<T>): Promise<T | undefined> => {
    setBusy(true);
    try {
      return await work();
    } catch (error) {
      say(refusal(error));
      return undefined;
    } finally {
      setBusy(false);
    }
  };

  /** Asks the website whether a payment has arrived. */
  const checkAgain = useCallback(async (): Promise<GetSupportResponse> => {
    const answer = await support.refresh();
    // A slower read from when the window regained focus may still be in flight.
    await client.cancelQueries({ queryKey: SUPPORT });
    client.setQueryData(SUPPORT, answer);
    if (answer.supporter) client.setQueryData<Flight>(BALLOON, "gone");
    return answer;
  }, [client, support]);

  const look = useCallback(async () => {
    await client.invalidateQueries({ queryKey: ACCOUNT, exact: true });
    // What was paid with this account counts here from now on. When the website is silent, the day's own look finds it.
    await checkAgain().catch(() => client.invalidateQueries({ queryKey: SUPPORT }));
  }, [checkAgain, client]);

  return {
    busy,
    start: (browserHere: boolean) => during(() => support.startSignIn(browserHere)),
    signedIn: look,
    checkAgain,
    check: () => during(checkAgain),
    signOut: () => during(async (): Promise<GetAccountResponse> => {
      const answer = await support.signOut();
      client.setQueryData(ACCOUNT, answer);
      await client.invalidateQueries({ queryKey: SUPPORT });
      return answer;
    }),
  };
}

type Flight = "passing" | "gone";

/**
 * A balloon goes by, at most twice a year. The API says when. It counts as seen once it is on the screen,
 * and it stays for as long as this window is open, or until it is answered. Whoever may only look cannot ride it.
 */
export function useBalloon(): { passing: boolean; ride: () => void; never: () => void } {
  const { support } = useApi();
  const say = useNotice();
  const client = useQueryClient();
  const { house } = usePicture();
  const { shown, keep } = useWorld();
  const { data } = useSupport();
  const mayChange = useMayChange();
  const { data: flight } = useQuery<Flight | null>({ queryKey: BALLOON, queryFn: () => null, staleTime: Infinity, gcTime: Infinity });
  const away = (house?.houses ?? []).filter((one) => !one.free);
  const far = (house?.places ?? []).filter((one) => !one.free);
  return {
    passing: mayChange && !!data && !data.supporter && data.amounts.length > 0 && flight !== "gone" && away.length > 0 && far.length > 0 && (flight === "passing" || data.mayInvite),
    ride: () => {
      const [to, place] = [away[Math.floor(Math.random() * away.length)], far[Math.floor(Math.random() * far.length)]];
      client.setQueryData<Flight>(BALLOON, "gone");
      if (to && place) keep({ ...shown, house: to.id, place: place.id }, true);
    },
    never: () => {
      client.setQueryData<Flight>(BALLOON, "gone");
      void support.invitation({ neverAgain: true }).catch((error: unknown) => { say(refusal(error)); });
    },
  };
}

/** Tells the API once that the balloon was seen. */
export function useBalloonSeen(passing: boolean): void {
  const { support } = useApi();
  const client = useQueryClient();
  useEffect(() => {
    if (!passing || client.getQueryData<Flight | null>(BALLOON)) return;
    client.setQueryData<Flight>(BALLOON, "passing");
    void support.invitation({ seen: true }).catch(() => undefined);
  }, [client, passing, support]);
}
