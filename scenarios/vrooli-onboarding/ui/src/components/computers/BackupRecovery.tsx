import { Code, ConnectError } from "@connectrpc/connect";
import { useQuery } from "@tanstack/react-query";
import { RecoveryState, type Backup, type ListCopyResponse, type Recovery, type SavedItem } from "@vrooli/proto-types/data-backup-manager/v1/heldcopy/heldcopy_pb";
import { Input } from "@vrooli/react-component-library/Input/1";
import { useEffect, useId, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useCopy } from "../../hooks/useCopy";
import { useMayChangeHere } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { momentOf, sentence, size } from "../../lib/words";
import { Press } from "../pieces/controls";
import { Badge } from "../pieces/icons";
import { Dozen } from "../pieces/lists";
import { Facts, Note, Waiting, Words } from "../pieces/words";

const itemName = (item: SavedItem) => t("backup.item", { owner: item.owner, name: item.name });

function trouble(error: unknown): string {
  const { code, rawMessage } = ConnectError.from(error);
  if (code === Code.Unauthenticated) return t("backup.owner");
  if (code === Code.PermissionDenied) return t("backup.denied");
  if (code === Code.Unavailable || code === Code.Unimplemented || code === Code.Unknown) return t("backup.unavailable");
  return sentence(rawMessage);
}

/** Opening the section is the first time we wake the backup app. Only this
 * computer can receive the files. The owner keeps progress across reloads. */
export function BackupRecovery() {
  const { backups } = useApi();
  const mayChange = useMayChangeHere();
  const [started, setStarted] = useState<Recovery>();
  const [previous, setPrevious] = useState<string>();
  const latest = useQuery({
    queryKey: ["backup recovery", started?.id ?? ""],
    enabled: mayChange,
    queryFn: ({ signal }) => backups.getRecovery({ id: started?.id }, { signal }),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchInterval: ({ state }) => state.data?.recovery && !state.data.recovery.finished ? 2_000 : false,
  });
  const receipt = latest.data?.recovery ?? started;
  if (!mayChange) return <Note icon="lock">{t("backup.denied")}</Note>;
  if (!receipt && latest.isPending) return <Waiting />;
  return (
    <>
      {latest.error ? (
        <>
          <Note icon="mind" tone="bad">{receipt ? t("backup.checkAgain") : trouble(latest.error)}</Note>
          <div className="acts"><Press disabled={latest.isFetching} onClick={() => { void latest.refetch(); }}>{t("backup.check")}</Press></div>
        </>
      ) : null}
      {receipt && (!receipt.finished || previous !== receipt.id) ? (
        <Status receipt={receipt} another={() => { setPrevious(receipt.id); setStarted(undefined); }} />
      ) : latest.error ? null : (
        <Preview onStart={(saved) => { setStarted(saved); setPrevious(undefined); }} check={() => { void latest.refetch(); }} />
      )}
    </>
  );
}

function Source({ backup }: { backup: Backup }) {
  return <Facts facts={[[t("backup.name"), backup.name], backup.computer && [t("backup.computer"), backup.computer]]} />;
}

function Folder({ title, path }: { title: string; path: string }) {
  return <div className="rows"><b>{title}</b><div className="folder"><code>{path}</code></div></div>;
}

function Preview({ onStart, check }: { onStart: (receipt: Recovery) => void; check: () => void }) {
  const { backups } = useApi();
  const id = useId();
  const [folder, setFolder] = useState("");
  const [backup, setBackup] = useState<Backup>();
  const [plan, setPlan] = useState<ListCopyResponse>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const preview = async () => {
    if (!folder.trim() || busy) return;
    setBusy(true);
    setBackup(undefined);
    setError("");
    try {
      const { backup: found } = await backups.describeCopy({ folder: folder.trim() });
      setBackup(found);
      const fresh = await backups.listCopy({ folder: folder.trim() });
      setBackup(fresh.backup);
      setPlan(fresh);
    } catch (problem) {
      setError(trouble(problem));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      {!plan ? (
        <form className="field" onSubmit={(event) => { event.preventDefault(); void preview(); }}>
          <label htmlFor={id}>{t("backup.path")}</label>
          <Input id={id} disabled={busy} value={folder} autoComplete="off" spellCheck={false} aria-describedby={id + "-hint"} onChange={(event) => { setFolder(event.target.value); setBackup(undefined); setError(""); }} />
          <p id={id + "-hint"} className="fine">{t("backup.pathHint")}</p>
          <div className="acts"><Press type="submit" disabled={!folder.trim() || busy} look="main">{t(busy ? "backup.looking" : "backup.look")}</Press></div>
        </form>
      ) : null}
      {backup ? <Source backup={backup} /> : null}
      {error ? <Note icon="mind" tone="bad">{error}</Note> : null}
      {plan ? <ChooseItems plan={plan} onStart={onStart} check={check} back={() => { setPlan(undefined); setBackup(undefined); }} /> : null}
    </>
  );
}

function ChooseItems({ plan, onStart, check, back }: { plan: ListCopyResponse; onStart: (receipt: Recovery) => void; check: () => void; back: () => void }) {
  const { backups } = useApi();
  const [selected, setSelected] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [uncertain, setUncertain] = useState(false);
  const key = useRef<string>();
  const change = (ids: string[]) => {
    setSelected(ids);
    key.current = undefined;
    setError("");
  };
  const picked = new Set(selected);
  const total = plan.items.reduce((sum, item) => sum + (picked.has(item.snapshotId) ? item.bytes : 0n), 0n);
  const all = selected.length === plan.items.length;
  const start = async () => {
    if (busy || !selected.length || !plan.backup) return;
    setBusy(true);
    setError("");
    try {
      const { recovery } = await backups.startRecovery({
        folder: plan.backup.folder, planDigest: plan.planDigest, snapshotIds: selected, idempotencyKey: key.current ??= crypto.randomUUID(),
      });
      if (recovery) onStart(recovery);
      else setUncertain(true);
    } catch (problem) {
      const code = ConnectError.from(problem).code;
      setUncertain([Code.Unknown, Code.Unavailable, Code.DeadlineExceeded].includes(code));
      setError(trouble(problem));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      {plan.unread > 0n ? <Note icon="mind">{t("backup.unread", { count: Number(plan.unread) })}</Note> : null}
      {plan.items.length ? (
        <>
          <p>{t("backup.choose")}</p>
          <button className="textbutton" type="button" disabled={busy || uncertain} onClick={() => { change(all ? [] : plan.items.map((item) => item.snapshotId)); }}>{t(all ? "backup.clear" : "backup.select")}</button>
          <Dozen name="backup items" items={plan.items} className="list" render={(item) => {
            const { snapshotId, savedAt } = item;
            const yes = picked.has(snapshotId);
            return (
              <li key={snapshotId}>
                <button type="button" className="row" aria-pressed={yes} disabled={busy || uncertain} onClick={() => { change(yes ? selected.filter((id) => id !== snapshotId) : [...selected, snapshotId]); }}>
                  <Badge on={yes} />
                  <Words name={itemName(item)} note={[size(item.bytes), savedAt ? momentOf(savedAt, new Date(), true) : ""].filter(Boolean).join(" · ")} />
                </button>
              </li>
            );
          }} />
          <Folder title={selected.length ? t("backup.outputWithSize", { size: size(total) }) : t("backup.output")} path={plan.outputRoot} />
          <p className="fine">{t("backup.separate")}</p>
          {plan.needsAttachment ? <Note icon="mind">{t("backup.attach")}</Note> : null}
          {error ? <Note icon="mind" tone="bad">{error}</Note> : null}
          {uncertain ? <Note icon="mind">{t("backup.checkAgain")}</Note> : null}
        </>
      ) : <Note icon="mind">{t("backup.empty")}</Note>}
      <div className="acts">
        {uncertain ? <Press onClick={check}>{t("backup.check")}</Press> : null}
        {plan.items.length ? <Press look="main" disabled={!selected.length || !plan.backup || busy} onClick={() => { void start(); }}>{busy ? t("backup.busy") : t("backup.recover", { count: selected.length })}</Press> : null}
        <button type="button" className="textbutton" disabled={busy} onClick={back}>{t("backup.change")}</button>
      </div>
    </>
  );
}

const stateName: Partial<Record<RecoveryState, string>> = {
  [RecoveryState.UNSPECIFIED]: "backup.uncertain",
  [RecoveryState.WAITING]: "backup.waiting",
  [RecoveryState.RESTORING]: "backup.working",
  [RecoveryState.CHECKING]: "backup.checking",
  [RecoveryState.RECOVERED]: "backup.here",
  [RecoveryState.FAILED]: "backup.failed",
};

function Status({ receipt, another }: { receipt: Recovery; another: () => void }) {
  const copy = useCopy();
  const summary = useRef<HTMLParagraphElement>(null);
  useEffect(() => { summary.current?.focus(); }, [receipt.id]);
  const { backup, finished, attached, items, folder } = receipt;
  const done = items.filter(({ state }) => state === RecoveryState.RECOVERED).length;
  const complete = done > 0 && done === items.length;
  const title = !finished ? "backup.following" : complete ? "backup.complete" : "backup.partial";
  const order = [RecoveryState.RESTORING, RecoveryState.CHECKING, RecoveryState.FAILED, RecoveryState.WAITING, RecoveryState.RECOVERED];
  const sorted = [...items].sort((a, b) => order.indexOf(a.state) - order.indexOf(b.state));
  return (
    <>
      <p ref={summary} tabIndex={-1} role="status" className="sub">{t(title, { done, count: items.length })}</p>
      {backup ? <Source backup={backup} /> : null}
      {attached ? <p className="fine">{t("backup.attached")}</p> : null}
      <Dozen name="recovery progress" items={sorted} className="list tight" render={({ item, state, reason, folder: location }) => (
        <li key={item?.snapshotId} className="row">
          <i className="dot" data-state={state === RecoveryState.RECOVERED ? "on" : state === RecoveryState.FAILED ? "stopped" : state === RecoveryState.WAITING ? "asleep" : "starting"} aria-hidden="true" />
          <Words name={item ? itemName(item) : t("backup.uncertain")} note={reason || location.split(/[\\/]/).at(-1)} />
          <span className="side">{t(stateName[state] ?? "backup.uncertain")}</span>
        </li>
      )} />
      {folder && (finished || done > 0) ? <Folder title={t("backup.folder")} path={folder} /> : null}
      <div className="acts">
        {folder && (finished || done > 0) ? <Press onClick={() => { void copy(folder); }}>{t("backup.copy")}</Press> : null}
        {finished ? <button type="button" className="textbutton" onClick={another}>{t("backup.new")}</button> : null}
      </div>
    </>
  );
}
