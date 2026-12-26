import { HardwarePicture, Note, Panel, PanelLoading, explain, hereName, useCandidates, useCompute, useComputers, useRefresh, useWatcher, useProblem } from "@vrooli/compute-ui";
import type { Candidate } from "@vrooli/proto-types/compute-manager/v1/watch/watch_pb";
import { WatchState } from "@vrooli/proto-types/compute-manager/v1/watch/watch_pb";
import { KeyRound } from "lucide-react";
import { useState } from "react";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

/** Which computer ends rentals on time while this one is off. */
export default function WatcherPanel() {
  const { t } = useTranslation();
  const { clients, f, w, close, say } = useCompute();
  const refresh = useRefresh();
  const query = useCandidates();
  const watcher = useWatcher().data?.watcher;
  const computers = useComputers().data?.computers;
  const [choosing, setChoosing] = useState<string>();
  const [problem, setProblem] = useProblem();
  const here = hereName(computers, w);
  const title = t(strings.watcher.title);
  if (query.isPending) return <PanelLoading title={title} />;
  if (!query.data) return <Panel title={title}><div role="alert"><Note hot>{explain(query.error, w)}</Note></div></Panel>;

  // This computer is the last choice below, where it says what that means.
  const candidates = query.data.candidates.filter((one) => one.reason !== "this_computer");
  const full = [...new Set(candidates.flatMap((one) => one.keys.filter((key) => key.scope === "full").map((key) => key.providerName)))];
  const current = watcher?.next?.computerId || (watcher?.state === WatchState.NONE ? "" : watcher?.computerId) || "";
  const note = (one: Candidate): string => {
    if (one.usable) return t(one.kind === "own_computer" ? strings.watcher.own : strings.watcher.server);
    switch (one.reason) {
      case "store_needs_a_person": return t(strings.watcher.needsPerson);
      case "not_answering": return t(strings.watcher.away);
      case "needs_full_access": return t(strings.watcher.needsAccess);
      case "needs_update": return t(strings.watcher.needsUpdate);
      case "ends": return t(strings.watcher.ends);
      case "runs_tasks_for_rent": return t(strings.watcher.forRent);
      case "starts_after_sign_in": return t(strings.watcher.afterSignIn);
      case "store_unknown": return t(strings.watcher.unknown);
      case "no_watcher_in_this_copy": return t(strings.watcher.notHere);
      default: return t(strings.watcher.cant);
    }
  };
  const choose = async (computerId: string, name: string) => {
    if (choosing !== undefined) return;
    if (computerId === current) {
      close();
      return;
    }
    setChoosing(computerId);
    setProblem("");
    try {
      const { watcher: now } = await clients.watch.chooseWatcher({ computerId });
      await refresh();
      close();
      const watching = now?.state === WatchState.WATCHING && now.computerId === computerId;
      say(computerId === "" ? t(strings.watcher.nobody, { here }) : t(watching ? strings.watcher.chosen : strings.watcher.getting, { name }));
    } catch (error) {
      setProblem(explain(error, w));
      setChoosing(undefined);
    }
  };
  return (
    <Panel title={title}>
      <p>{t(strings.watcher.text)}</p>
      {full.length > 0 && <Note icon={KeyRound}>{t(strings.watcher.fullKey, { providers: f.list(full) })}</Note>}
      {problem && <div role="alert"><Note hot>{problem}</Note></div>}
      <ul className="vc-opts cm-pad" data-testid={selectors.watcher.choices}>
        {candidates.map((one) => (
          <li key={one.computerId}>
            <button type="button" className="vc-opt" aria-pressed={current === one.computerId} disabled={!one.usable || choosing !== undefined} aria-busy={choosing === one.computerId} onClick={() => { void choose(one.computerId, one.name); }}>
              <HardwarePicture kind={computers?.find((computer) => computer.id === one.computerId)?.hardware?.picture} />
              <span><b>{one.name}</b><small>{note(one)}</small>{one.usable && one.willStartWithoutSignIn && <small>{t(strings.watcher.runsAlways)}</small>}</span>
            </button>
          </li>
        ))}
        <li>
          <button type="button" className="vc-opt" aria-pressed={current === ""} disabled={choosing !== undefined} aria-busy={choosing === ""} onClick={() => { void choose("", here); }}>
            <HardwarePicture kind={computers?.find((computer) => computer.thisComputer)?.hardware?.picture} />
            <span><b>{t(strings.watcher.none, { here })}</b><small>{t(strings.watcher.noneNote)}</small></span>
          </button>
        </li>
      </ul>
    </Panel>
  );
}
