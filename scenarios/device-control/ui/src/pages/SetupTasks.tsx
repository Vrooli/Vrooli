import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";

import {
  cancelSetupTask,
  getSetupTask,
  listSetupTasks,
  setupKeys,
  type SetupTask,
} from "../api/deviceTypes";
import { activatePack, getPack, packKeys } from "../api/packs";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

function statusLabel(task: SetupTask) {
  switch (task.status) {
    case "running":
      return strings.setup.working;
    case "ready":
      return strings.setup.ready;
    case "needs_person":
      return strings.setup.needsPerson;
    case "cancelled":
      return strings.setup.stopped;
    default:
      return strings.setup.failed;
  }
}

export function SetupTasks() {
  const { t } = useTranslation();
  const query = useQueryClient();
  const [params, setParams] = useSearchParams();
  const runParam = params.get("setup") ?? "";
  const list = useQuery({
    queryKey: setupKeys.list,
    queryFn: ({ signal }) => listSetupTasks(signal),
    refetchInterval: (state) =>
      state.state.data?.tasks?.some((task) => task.status === "running") ? 2000 : false,
  });
  const tasks = useMemo(() => list.data?.tasks ?? [], [list.data]);
  const selectedId = runParam || tasks[0]?.id || "";
  const taskQuery = useQuery({
    queryKey: setupKeys.task(selectedId),
    queryFn: ({ signal }) => getSetupTask(selectedId, signal),
    enabled: Boolean(selectedId),
    refetchInterval: (state) => (state.state.data?.task?.status === "running" ? 2000 : false),
  });
  const task = taskQuery.data?.task ?? tasks.find((item) => item.id === selectedId);
  const cancel = useMutation({
    mutationFn: (id: string) => cancelSetupTask(id),
    onSettled: () => query.invalidateQueries({ queryKey: setupKeys.all }),
  });

  if (!runParam && tasks.length === 0) return null;

  return (
    <section className="setup-tasks stack" aria-labelledby="setup-tasks-title">
      <div className="row wrap">
        <div className="grow">
          <h2 id="setup-tasks-title">{t(strings.setup.agentTitle)}</h2>
          <p className="muted">{t(strings.setup.agentLead)}</p>
        </div>
        {tasks.length > 1 && (
          <label className="field">
            {t(strings.setup.runs)}
            <select
              value={selectedId}
              onChange={(event) => setParams({ setup: event.target.value })}
            >
              {tasks.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name} · {t(statusLabel(item))}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      <Failure error={list.error} retry={() => void list.refetch()} />
      {!task && (taskQuery.isLoading || list.isLoading) && <Loading />}
      {!task && !taskQuery.isLoading && list.isSuccess && (
        <p className="muted">{t(strings.setup.noTasks)}</p>
      )}
      {task && (
        <>
          <div className="panel setup-banner row wrap">
            <div className="grow">
              <strong>{task.name}</strong>
              <small>
                {task.maker}
                {task.model ? " · " + task.model : ""}
              </small>
            </div>
            <span className="sessions-pill" data-state={task.status === "running" ? "active" : undefined}>
              {t(statusLabel(task))}
            </span>
            {task.status === "running" && (
              <button
                type="button"
                className="ghost"
                disabled={cancel.isPending}
                onClick={() => cancel.mutate(task.id)}
              >
                {t(cancel.isPending ? strings.setup.stopping : strings.setup.stop)}
              </button>
            )}
          </div>
          <Failure error={cancel.error ?? taskQuery.error} />
          <div className="sessions-layout">
            <div className="panel stack tight">
              <h3>{t(strings.setup.phases)}</h3>
              <div className="sessions-list">
                {task.phases.map((phase, index) => (
                  <div
                    key={phase.id}
                    className={
                      "sessions-item" +
                      (phase.status === "done" ? " active" : "") +
                      (task.status === "running" && index === 0 ? " active" : "")
                    }
                  >
                    <strong>{phase.title}</strong>
                    <small>
                      {phase.status === "done"
                        ? t(strings.setup.phaseDone)
                        : task.status === "running" && index === 0
                          ? t(strings.setup.phaseActive)
                          : t(strings.setup.phasePending)}
                    </small>
                  </div>
                ))}
              </div>
            </div>
            <div className="panel stack setup-detail">
              <div className="row wrap">
                <h3 className="grow">{task.name}</h3>
                <span className="sessions-pill">{t(statusLabel(task))}</span>
              </div>
              {task.status === "running" && (
                <>
                  <p>{t(strings.setup.runningLead)}</p>
                  <Loading>{t(strings.setup.workingLead)}</Loading>
                </>
              )}
              {task.status === "needs_person" && (
                <div className="status-panel" data-tone="attention">
                  <span className="status-state">{t(strings.setup.needsPerson)}</span>
                  <strong>{t(strings.setup.needsTitle)}</strong>
                  <p>{task.result?.note || task.error || t(strings.setup.needsLead)}</p>
                </div>
              )}
              {task.status === "failed" && (
                <div className="status-panel" data-tone="blocked">
                  <span className="status-state">{t(strings.setup.failed)}</span>
                  <strong>{t(strings.setup.failedTitle)}</strong>
                  <p>{task.error || task.result?.note || t(strings.setup.failedLead)}</p>
                </div>
              )}
              {task.status === "cancelled" && <p>{t(strings.setup.stoppedLead)}</p>}
              {task.status === "ready" && task.result && (
                <ReadyToFinish task={task} />
              )}
            </div>
          </div>
        </>
      )}
    </section>
  );
}

function ReadyToFinish({ task }: { task: SetupTask }) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const packId = task.result?.pack_id ?? "";
  const pack = useQuery({
    queryKey: packKeys.detail(packId),
    queryFn: ({ signal }) => getPack(packId, signal),
    enabled: Boolean(packId),
  });
  const [selected, setSelected] = useState<string[]>([]);
  const capabilities = pack.data?.pack.capabilities ?? [];
  useEffect(() => {
    if (capabilities.length > 0) setSelected(capabilities.map((capability) => capability.id));
  }, [capabilities]);
  const activate = useMutation({
    mutationFn: () => activatePack(packId, selected),
    onSuccess: () => {
      void query.invalidateQueries({ queryKey: packKeys.all });
      void query.invalidateQueries({ queryKey: packKeys.detail(packId) });
    },
  });
  const active = activate.isSuccess || pack.data?.activation.active === true;
  return (
    <div className="stack setup-ready">
      <div className="status-panel" data-tone="ready">
        <span className="status-state">{t(strings.setup.ready)}</span>
        <strong>{t(strings.setup.readyTitle)}</strong>
        <p>{task.result?.note || t(strings.setup.readyLead)}</p>
      </div>
      {pack.isLoading && <Loading />}
      <Failure error={pack.error} retry={() => void pack.refetch()} />
      {pack.data && (
        <>
          <h4>{t(strings.setup.moreThan)}</h4>
          <p className="muted">
            {t(strings.setup.packMeta, {
              count: capabilities.length,
              fixtures: task.result?.fixtures_replayed ?? 0,
            })}
          </p>
          <div className="stack tight">
            {capabilities.map((capability) => (
              <label className="row setup-capability" key={capability.id}>
                <span className="grow">
                  <strong>{capability.name || capability.id}</strong>
                  {capability.description && <small>{capability.description}</small>}
                </span>
                <input
                  type="checkbox"
                  checked={selected.includes(capability.id)}
                  disabled={active}
                  onChange={() =>
                    setSelected((current) =>
                      current.includes(capability.id)
                        ? current.filter((item) => item !== capability.id)
                        : [...current, capability.id],
                    )
                  }
                />
              </label>
            ))}
          </div>
          {!!task.result?.remaining_unknowns?.length && (
            <details>
              <summary>{t(strings.setup.unknowns)}</summary>
              <ul>
                {task.result.remaining_unknowns.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            </details>
          )}
          <Failure error={activate.error} />
          <div className="row wrap">
            <button
              type="button"
              className="primary"
              disabled={activate.isPending || active || selected.length === 0}
              onClick={() => activate.mutate()}
            >
              {t(active ? strings.setup.enabled : strings.setup.enable, { count: selected.length })}
            </button>
            <Link className="button" to={`/library?pack=${encodeURIComponent(packId)}`}>
              {t(strings.setup.viewLibrary)}
            </Link>
          </div>
        </>
      )}
    </div>
  );
}
