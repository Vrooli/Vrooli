import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/react-query";
import type { GetWorkBackupCheckResponse, GetWorkBackupRunResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/backup/backup_pb";
import { useEffect, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useMayChangeHere } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { atMoment, momentOf, sentence } from "../../lib/words";
import { Go, Press, Slot } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Facts, Note, Waiting, Words } from "../pieces/words";

function trouble(error: unknown): string {
  const { code, rawMessage } = ConnectError.from(error);
  if (code === Code.Unavailable || code === Code.Unimplemented || code === Code.Unknown) return t("workBackup.unavailable");
  if (code === Code.FailedPrecondition) return sentence(rawMessage);
  return t("workBackup.failed");
}

const stateWord: Record<string, string> = {
  saved: "workBackup.saved",
  failed: "workBackup.failedItem",
  blocked: "workBackup.blockedItem",
  unknown: "workBackup.unknownItem",
};

/** Saves the app data in Data Backup Manager through its existing manual plan. */
export function WorkBackup() {
  const { setup } = useApi();
  const mayChange = useMayChangeHere();
  const [choice, setChoice] = useState("");
  const [runId, setRunId] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [checkBusy, setCheckBusy] = useState(false);
  const [checkError, setCheckError] = useState("");
  const key = useRef<string>();
  const checkKey = useRef<string>();
  const read = useQuery({ queryKey: ["work backup"], queryFn: ({ signal }) => setup.workBackup({ signal }), staleTime: 0, retry: false });
  const data = read.data;
  const destinationId = choice || data?.destinations[0]?.id || "";
  const plan = useQuery({
    queryKey: ["work backup plan", destinationId],
    enabled: Boolean(destinationId) && Boolean(data?.hasWork) && Boolean(data?.destinations.length),
    queryFn: ({ signal }) => setup.planWorkBackup(destinationId, { signal }),
    staleTime: 0, retry: false,
  });
  const run = useQuery({
    queryKey: ["work backup run", runId ?? ""],
    enabled: Boolean(runId),
    queryFn: ({ signal }) => setup.workBackupRun(runId ?? "", { signal }),
    refetchInterval: ({ state }) => (state.data && !state.data.finished ? 2_000 : false),
    staleTime: 0, gcTime: 0, retry: false,
  });
  const check = useQuery({
    queryKey: ["work backup check", destinationId],
    enabled: Boolean(destinationId) && Boolean(data?.available),
    queryFn: ({ signal }) => setup.workBackupCheck(destinationId, { signal }),
    refetchInterval: ({ state }) => (state.data && state.data.status === "checking" ? 2_000 : false),
    staleTime: 0, gcTime: 0, retry: false,
  });
  const receipt = run.data;
  const finished = receipt?.finished;
  const refetchRead = read.refetch;
  const refetchCheck = check.refetch;
  useEffect(() => {
    if (!finished) return;
    void refetchRead();
    void refetchCheck();
  }, [finished, refetchRead, refetchCheck]);
  const start = async () => {
    if (!plan.data || plan.data.blocked || busy) return;
    setBusy(true);
    setError("");
    try {
      const answer = await setup.startWorkBackup(destinationId, plan.data.planDigest, key.current ??= crypto.randomUUID());
      setRunId(answer.runId);
    } catch (caught) {
      const code = ConnectError.from(caught).code;
      if (code === Code.FailedPrecondition) void plan.refetch();
      setError(trouble(caught));
    } finally {
      setBusy(false);
    }
  };
  const startCheck = async () => {
    if (!plan.data || plan.data.blocked || checkBusy || !check.data?.canCheck) return;
    setCheckBusy(true);
    setCheckError("");
    try {
      await setup.startWorkBackupCheck(destinationId, plan.data.planDigest, checkKey.current ??= crypto.randomUUID());
      void refetchCheck();
    } catch (caught) {
      const code = ConnectError.from(caught).code;
      if (code === Code.FailedPrecondition) {
        void refetchCheck();
        void plan.refetch();
      }
      setCheckError(trouble(caught));
    } finally {
      setCheckBusy(false);
    }
  };
  const again = () => { key.current = undefined; setRunId(undefined); setError(""); void plan.refetch(); };
  const choose = (id: string) => { setChoice(id); key.current = undefined; checkKey.current = undefined; setCheckError(""); };
  const showCheck = Boolean(destinationId) && Boolean(data?.available) && (Boolean(data?.hasWork) || Boolean(check.data?.saved) || (check.data !== undefined && check.data.status !== "no_copy"));
  return (
    <>
      <h2>{t("workBackup.title")}</h2>
      <p className="fine">{t("workBackup.purpose")}</p>
      {read.error ? <Note icon="mind" tone="bad">{t("workBackup.unavailable")}</Note> : null}
      {!data && read.isPending ? <Waiting /> : null}
      {data ? (
        <>
          {data.trouble ? <Note icon="mind" tone="bad">{sentence(data.trouble)}</Note> : null}
          {!data.hasWork ? <p className="fine">{t("workBackup.nothing")}</p> : null}
          {data.hasWork && data.destinations.length > 0 ? (
            <>
              {data.destinations.length > 1 ? (
                <Slot question={t("workBackup.where")} value={destinationId} options={data.destinations.map((one) => ({ id: one.id, name: one.name }))} onChoose={choose} />
              ) : <p className="fine">{t("workBackup.whereValue", { name: data.destinations[0]?.name ?? "" })}</p>}
              {plan.isPending ? <Waiting /> : null}
              {plan.error ? <Note icon="mind" tone="bad">{trouble(plan.error)}</Note> : null}
              {plan.data ? (
                <>
                  {plan.data.blocked ? <Note icon="mind">{sentence(plan.data.reason)}</Note> : <p>{sentence(plan.data.sentence)}</p>}
                  {plan.data.warnings.map((warning) => <Note key={warning} icon="mind">{sentence(warning)}</Note>)}
                  {!plan.data.blocked && !receipt ? (
                    <div className="acts">
                      <Press look="main" disabled={!mayChange || busy} onClick={() => { void start(); }}>{t(busy ? "workBackup.starting" : "workBackup.start")}</Press>
                    </div>
                  ) : null}
                </>
              ) : null}
            </>
          ) : null}
          {receipt ? <RunStatus runId={runId ?? ""} receipt={receipt} onAgain={again} onCheck={() => { void run.refetch(); }} /> : null}
          {error ? <Note icon="mind" tone="bad">{error}</Note> : null}
          {run.error && receipt ? <Note icon="mind" tone="bad">{trouble(run.error)}</Note> : null}
          {receipt && !receipt.finished ? <Note icon="mind">{t("workBackup.checkAgain")}</Note> : null}
          {showCheck ? (
            <CheckStatus
              check={check.data} error={check.error} busy={checkBusy} errorText={checkError}
              planDigest={plan.data && !plan.data.blocked ? plan.data.planDigest : ""}
              mayChange={mayChange} onStart={() => { void startCheck(); }} onCheck={() => { void check.refetch(); }}
            />
          ) : null}
          <div className="acts">
            <Go to="/computers/bring" className="textbutton">{t("workBackup.restoreFiles")}</Go>
            {/^https?:\/\//.test(data.restoreHref) ? <a className="textbutton" href={data.restoreHref} target="_blank" rel="noreferrer">{t("workBackup.restoreOpen")}</a> : null}
            {/^https?:\/\//.test(data.manageHref) ? <a className="textbutton" href={data.manageHref} target="_blank" rel="noreferrer">{t("workBackup.manage")}</a> : null}
          </div>
          <p className="fine">{t("workBackup.heldCopyNote")}</p>
        </>
      ) : null}
    </>
  );
}

function CheckStatus({ check, error, busy, errorText, planDigest, mayChange, onStart, onCheck }: {
  check?: GetWorkBackupCheckResponse; error: unknown; busy: boolean; errorText: string;
  planDigest: string; mayChange: boolean; onStart: () => void; onCheck: () => void;
}) {
  const destination = check?.destinationName || t("workBackup.thatPlace");
  const moment = check?.verifiedAt ? atMoment(check.verifiedAt) : "";
  const checked = t("workBackup.checked", { destination, moment });
  const older = t("workBackup.checkedOlder", { destination, moment });
  return (
    <>
      <h3>{t("workBackup.checkTitle")}</h3>
      <p className="fine">{t("workBackup.checkPurpose")}</p>
      {error && !check ? <Note icon="mind" tone="bad">{t("workBackup.checkUnavailable")}</Note> : null}
      {!check && !error ? <Waiting /> : null}
      {check ? (
        <>
          {check.status === "checking" ? <Note icon="mind">{t("workBackup.checking")}</Note> : null}
          {check.status === "verified" ? <Note icon={check.current ? "tick" : "mind"}>{check.current ? checked : older}</Note> : null}
          {check.status === "never" ? <Note icon="mind">{t("workBackup.unchecked")}</Note> : null}
          {check.status === "failed" ? <Note icon="mind" tone="bad">{t("workBackup.checkFailed")}</Note> : null}
          {check.status === "interrupted" ? <Note icon="mind">{t("workBackup.checkInterrupted")}</Note> : null}
          {check.status === "unknown" ? <Note icon="mind" tone="bad">{sentence(check.message || t("workBackup.checkUnknown"))}</Note> : null}
          {check.status === "stale" ? <Note icon="mind" tone="bad">{sentence(check.message || check.reason || t("workBackup.checkStale"))}</Note> : null}
          {check.status === "unsupported" ? <Note icon="mind" tone="bad">{sentence(check.message || t("workBackup.checkUnsupported"))}</Note> : null}
          {check.status === "unavailable" ? <Note icon="mind" tone="bad">{sentence(check.message || t("workBackup.checkUnavailable"))}</Note> : null}
          {check.status === "no_copy" ? <p className="fine">{sentence(check.reason || check.message || t("workBackup.checkSaveFirst"))}</p> : null}
          {check.status === "failed" || check.status === "interrupted" ? (
            <>
              {check.message ? <p className="fine">{sentence(check.message)}</p> : null}
              {check.nextAction ? <p className="fine">{sentence(check.nextAction)}</p> : null}
            </>
          ) : null}
          <Facts facts={[
            check.savedAt ? [t("workBackup.lastSaved"), momentOf(check.savedAt)] : false,
            check.verifiedAt ? [t("workBackup.lastChecked"), momentOf(check.verifiedAt)] : false,
          ]} />
          {check.status === "checking" ? (
            <div className="acts"><button type="button" className="textbutton" onClick={onCheck}>{t("workBackup.check")}</button></div>
          ) : null}
          {check.canCheck && planDigest ? (
            <div className="acts">
              <Press look={check.status === "verified" && check.current ? "plain" : "main"} disabled={!mayChange || busy} onClick={onStart}>
                {t(busy ? "workBackup.checkStarting" : check.status === "verified" || check.status === "failed" || check.status === "interrupted" ? "workBackup.checkSavedAgain" : "workBackup.checkSaved")}
              </Press>
            </div>
          ) : null}
          {check.reason && check.status !== "no_copy" && check.status !== "stale" && check.status !== "unknown" && check.status !== "checking" ? <p className="fine">{sentence(check.reason)}</p> : null}
        </>
      ) : null}
      {error && check ? <Note icon="mind" tone="bad">{trouble(error)}</Note> : null}
      {errorText ? <Note icon="mind" tone="bad">{errorText}</Note> : null}
      <p className="fine">{t("workBackup.checkLimits")}</p>
      <p className="fine">{t("workBackup.restorePath")}</p>
    </>
  );
}

function RunStatus({ runId, receipt, onAgain, onCheck }: { runId: string; receipt: GetWorkBackupRunResponse; onAgain: () => void; onCheck: () => void }) {
  const text = receipt.finished
    ? receipt.succeeded ? t("workBackup.complete") : receipt.status === "partial" ? t("workBackup.partial") : t("workBackup.failed")
    : t("workBackup.working");
  return (
    <>
      <p role="status" className="sub">{text}</p>
      {receipt.outcomes.length ? (
        <Dozen name={`work backup ${runId}`} className="list tight" items={receipt.outcomes} render={(one) => (
          <li key={`${one.label}-${one.status}-${one.reason}`} className="row">
            <Words name={one.label} note={one.reason ? sentence(one.reason) : undefined} />
            <span className="side">{t(stateWord[one.status] ?? "workBackup.unknownItem")}</span>
          </li>
        )} />
      ) : null}
      <div className="acts">
        {receipt.finished ? <button type="button" className="textbutton" onClick={onAgain}>{t("workBackup.again")}</button> : <Press onClick={onCheck}>{t("workBackup.check")}</Press>}
      </div>
    </>
  );
}
