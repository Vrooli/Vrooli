import { Code, ConnectError } from "@connectrpc/connect";
import { StepState, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useApi } from "../api/context";
import { packWishes, subjectOf } from "../api/wishes";
import { t } from "../i18n";
import { bySubject, contentOf, goesStraight } from "../lib/plan";
import { go, useHere } from "../lib/router";
import { and } from "../lib/words";
import { useMayChange, usePast, useRefresh, useRun } from "../hooks/useLibrary";
import { useLookOnly } from "../hooks/useLookOnly";
import { useNotice } from "../hooks/useNotice";
import { type AskedFor, type ChangeApi, ChangeContext, refusal, useChange } from "../hooks/useChange";

interface Asked {
  id: string;
  target: string;
  done: string;
  wishes: Wish[];
}

/** The library answers with one of these when something moved between the plan and the yes. */
const planIsOld = (error: unknown): boolean => {
  const { code } = ConnectError.from(error);
  return code === Code.FailedPrecondition || code === Code.Aborted || code === Code.NotFound;
};

/** Wish, plan, yes, progress, undo. Every screen changes things through here and in no other way. */
export function ChangeProvider({ children }: { children: ReactNode }) {
  const api = useApi();
  const say = useNotice();
  const mayChange = useMayChange();
  const lookOnly = useLookOnly();
  const past = usePast();
  const client = useQueryClient();
  const [running, setRunning] = useState<Asked[]>([]);
  const [planning, setPlanning] = useState<Wish[]>([]);
  const inHand = useRef(false);

  const showPlan = useCallback((wishes: Wish[], done: string, moved = false) => {
    const data: AskedFor = { wishes: packWishes(wishes), done, moved };
    go("/plan", { data, replace: moved });
  }, []);

  const approve = useCallback<ChangeApi["approve"]>(async (plan, wishes, done, { watch, data, again = () => api.plan(wishes), onOld } = {}) => {
    /** The yes counts for a newer plan too, when that says the very same. */
    const apply = async () => {
      try {
        return await api.apply(plan, crypto.randomUUID());
      } catch (error) {
        const fresh = planIsOld(error) ? await again() : undefined;
        if (!fresh || contentOf(fresh) !== contentOf(plan)) throw error;
        return api.apply(fresh, crypto.randomUUID());
      }
    };
    try {
      const { changeId } = await apply();
      setRunning((all) => [...all, { id: changeId, target: api.target, done, wishes }]);
      if (watch) go(`/changes/${encodeURIComponent(changeId)}`, { replace: true, data });
    } catch (error) {
      if (planIsOld(error)) (onOld ?? (() => { showPlan(wishes, done, true); }))();
      else say(refusal(error));
    }
  }, [api, say, showPlan]);

  const start = useCallback(async (asked: Wish[], done: (leftOut: string[]) => string, many: boolean) => {
    let [wishes, said] = [asked, done([])];
    if (inHand.current) return;
    if (!mayChange) {
      say({ text: lookOnly });
      return;
    }
    inHand.current = true;
    setPlanning(wishes);
    try {
      if (past) {
        const kept = await api.computers.queue(api.target, wishes, crypto.randomUUID());
        await client.invalidateQueries({ queryKey: ["computers"] });
        say({ text: t("waits.kept", { name: past.computer?.name }), undo: kept ? () => { void api.computers.cancel(kept.id).then(() => client.invalidateQueries({ queryKey: ["computers"] })).then(() => { say({ text: t("waits.cancelled") }); }); } : undefined });
        return;
      }
      let plan = await api.plan(wishes);
      const alone = [...new Set(plan.lifts.map((lift) => lift.appId))];
      const rest = wishes.filter((one) => !alone.includes(subjectOf(one)));
      if (many && alone.length && rest.length) {
        [wishes, said] = [rest, done(alone)];
        plan = await api.plan(wishes);
      }
      if (goesStraight(plan)) await approve(plan, wishes, said);
      else showPlan(wishes, said);
    } catch (error) {
      say(refusal(error));
    } finally {
      inHand.current = false;
      setPlanning([]);
    }
  }, [api, approve, client, lookOnly, mayChange, past, say, showPlan]);

  const ask = useCallback<ChangeApi["ask"]>((wishes, done) => start(wishes, () => done, false), [start]);
  const askMany = useCallback<ChangeApi["askMany"]>((wishes, done) => start(wishes, done, true), [start]);

  const forget = useCallback((id: string) => { setRunning((all) => all.filter((one) => one.id !== id)); }, []);

  const value = useMemo<ChangeApi>(() => {
    const open = [...running.filter((one) => one.target === api.target).flatMap((one) => one.wishes), ...planning];
    return {
      mayChange,
      busy: planning.length > 0,
      ask,
      askMany,
      approve,
      following: running.length > 0,
      wished: (appId) => open.map(({ wish }) => (wish.case === "setMode" && wish.value.appId === appId ? wish.value.mode : undefined)).filter(Boolean).at(-1),
      working: (id) => open.some((wish) => subjectOf(wish) === id),
    };
  }, [api.target, approve, ask, askMany, mayChange, planning, running]);

  return (
    <ChangeContext.Provider value={value}>
      {children}
      {running.filter((one) => one.target === api.target).map((one) => <Follow key={one.id} asked={one} onEnd={forget} />)}
    </ChangeContext.Provider>
  );
}

/** Stays with one change until it is finished, then says how it went and offers the way back. */
function Follow({ asked, onEnd }: { asked: Asked; onEnd: (id: string) => void }) {
  const { data } = useRun(asked.id);
  const { ask } = useChange();
  const say = useNotice();
  const refresh = useRefresh();
  const finished = data?.finished ?? false;
  const latest = useRef(ask);
  latest.current = ask;
  const here = useHere();
  const path = useRef(here.path);
  path.current = here.path;

  useEffect(() => {
    if (!finished || !data) return;
    const failed = bySubject(data.steps).filter((row) => row.state === StepState.FAILED).map((row) => row.name);
    const { undo } = data;
    const page = `/changes/${encodeURIComponent(asked.id)}`;
    // The page of the change itself says how it went, and has the way back.
    if (path.current === page) { /* Nothing to add. */ }
    else if (failed.length) say({ text: t("change.partly", { names: and(failed) }), link: { label: t("act.seeWhy"), path: page } });
    else say({ text: asked.done, undo: undo.length ? () => void latest.current(undo, t("change.undone")) : undefined });
    // The rows keep their wished state until the fresh list is here, so nothing flickers back.
    void refresh().finally(() => { onEnd(asked.id); });
  }, [finished, data, asked, say, refresh, onEnd]);
  return null;
}
