import { useLayoutEffect, useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { ApplyRunState, ApplyStepState, type GetApplyRunResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/apply/apply_pb";
import { cancelApply, fetchApplyPlan, fetchApplyRun, reviewApply, startApply } from "../api/apply";
import { i18n } from "../i18n";
import { fetchApplyRunWithReconnect, pollApplyRun } from "../lib/applyRun";

export type ApplyRunView = {
  run_id: string;
  status: ApplyRunState;
  status_name: string;
  items: Array<{ id: string; name: string; outcome: string; error?: string }>;
};

export function applyRunView(current: GetApplyRunResponse): ApplyRunView {
  return {
    run_id: current.runId,
    status: current.status,
    status_name: current.legacyStatus || ApplyRunState[current.status].toLowerCase().replace(/_/g, " "),
    items: current.steps.map((item) => ({
      id: item.id,
      name: item.name,
      outcome: item.legacyOutcome || ApplyStepState[item.state].toLowerCase().replace(/_/g, " ") || "unknown",
      error: item.error,
    })),
  };
}

function applyRunStorageKey(target: string) {
  return `vrooli-onboarding.apply-run.${target}`;
}

export function isApplyRunActive(status: ApplyRunState) {
  return status === ApplyRunState.PENDING || status === ApplyRunState.APPLYING;
}

function withoutKey<T>(values: Record<string, T>, key: string): Record<string, T> {
  const { [key]: _removed, ...remaining } = values;
  return remaining;
}

function applyRunLabel(status: ApplyRunState) {
  switch (status) {
    case ApplyRunState.APPLIED:
    case ApplyRunState.ALREADY_SATISFIED:
      return i18n.t("onboarding.readiness.applied");
    case ApplyRunState.PARTIALLY_APPLIED:
      return i18n.t("onboarding.readiness.partiallyApplied");
    case ApplyRunState.CANCELLED:
      return i18n.t("onboarding.readiness.cancelled");
    case ApplyRunState.INDETERMINATE:
      return i18n.t("onboarding.readiness.indeterminate");
    case ApplyRunState.FAILED:
      return i18n.t("onboarding.readiness.failed");
    default:
      return i18n.t("onboarding.readiness.running");
  }
}

export function useApplyRecovery(target: string, enabled: boolean, refetchReadiness: () => Promise<unknown>) {
  const [applyState, setApplyState] = useState<ApplyRunView | null>(null);
  const [applyError, setApplyError] = useState<string | null>(null);
  const [reconnecting, setReconnecting] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const applyController = useRef<AbortController | null>(null);
  const targetGeneration = useRef(0);
  const idempotencyKeys = useRef<Record<string, string>>({});
  const { data: plan, refetch: refetchPlan, isFetching: planFetching, isError: planError } = useQuery({
    queryKey: ["apply-plan", target],
    queryFn: () => fetchApplyPlan(target),
    enabled,
  });

  useEffect(() => () => applyController.current?.abort(), []);

  useLayoutEffect(() => {
    targetGeneration.current += 1;
    applyController.current?.abort();
    applyController.current = null;
    if (enabled) {
      setApplyState(null);
      setApplyError(null);
      setReconnecting(false);
      setCancelling(false);
    }
  }, [target, enabled]);

  const observeApplyRun = async (accepted: GetApplyRunResponse, operationTarget: string, expectedGeneration = targetGeneration.current) => {
    if (!enabled || expectedGeneration !== targetGeneration.current) return;
    applyController.current?.abort();
    const controller = new AbortController();
    applyController.current = controller;
    const generation = expectedGeneration;
    const update = (current: GetApplyRunResponse) => {
      if (generation !== targetGeneration.current || controller.signal.aborted) return;
      window.localStorage.setItem(applyRunStorageKey(operationTarget), current.runId);
      setApplyState(applyRunView(current));
    };
    update(accepted);
    let settled: GetApplyRunResponse;
    try {
      settled = await pollApplyRun(accepted, {
        fetchStatus: (runID) => fetchApplyRun(runID, operationTarget),
        onUpdate: update,
        onConnectionChange: (connected) => {
          if (generation === targetGeneration.current && !controller.signal.aborted) setReconnecting(!connected);
        },
        wait: (ms) => new Promise((resolve) => window.setTimeout(resolve, ms)),
        now: () => Date.now(),
        signal: controller.signal,
      });
    } catch {
      if (generation === targetGeneration.current && !controller.signal.aborted) {
        setReconnecting(false);
        setApplyError(i18n.t("onboarding.readiness.applyReconnectError"));
      }
      return;
    }
    if (generation !== targetGeneration.current || controller.signal.aborted) return;
    setApplyState(applyRunView(settled));
    setReconnecting(false);
  };

  useEffect(() => {
    if (!enabled) return;
    const operationTarget = target;
    const expectedGeneration = targetGeneration.current;
    const storedRunID = window.localStorage.getItem(applyRunStorageKey(operationTarget));
    if (!storedRunID) return;
    let cancelled = false;
    const controller = new AbortController();
    applyController.current?.abort();
    applyController.current = controller;
    void fetchApplyRunWithReconnect(storedRunID, {
      fetchStatus: (runID) => fetchApplyRun(runID, operationTarget),
      onConnectionChange: (connected) => {
        if (!cancelled && expectedGeneration === targetGeneration.current && !controller.signal.aborted) setReconnecting(!connected);
      },
      wait: (ms) => new Promise((resolve) => window.setTimeout(resolve, ms)),
      now: () => Date.now(),
      signal: controller.signal,
    })
      .then((run) => {
        if (run && !cancelled) void observeApplyRun(run, operationTarget, expectedGeneration);
      })
      .catch(() => {
        if (!cancelled && expectedGeneration === targetGeneration.current) {
          setReconnecting(false);
          setApplyError(i18n.t("onboarding.readiness.applyReconnectError"));
        }
      });
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [target, enabled]);

  const apply = async () => {
    if (applyState && isApplyRunActive(applyState.status)) return;
    setApplyError(null);
    const operationTarget = target;
    const expectedGeneration = targetGeneration.current;
    try {
      const refreshed = await refetchPlan();
      if (expectedGeneration !== targetGeneration.current) return;
      const currentPlan = refreshed.data;
      if (!currentPlan?.plan_id || !currentPlan.plan_digest || !currentPlan.revision) throw new Error("apply plan is not reviewable");
      const review = await reviewApply({ target: operationTarget, plan_id: currentPlan.plan_id, plan_digest: currentPlan.plan_digest, expected_revision: currentPlan.revision });
      if (expectedGeneration !== targetGeneration.current) return;
      const idempotencyKey = idempotencyKeys.current[operationTarget] ?? globalThis.crypto.randomUUID();
      idempotencyKeys.current = { ...idempotencyKeys.current, [operationTarget]: idempotencyKey };
      const accepted = await startApply({
        target: operationTarget,
        plan_id: review.planId,
        plan_digest: review.planDigest,
        expected_revision: review.revision,
        consent_receipt_id: review.consentReceiptId,
        idempotency_key: idempotencyKey,
      });
      if (!accepted.run) throw new Error("apply response did not include a run");
      idempotencyKeys.current = withoutKey(idempotencyKeys.current, operationTarget);
      window.localStorage.setItem(applyRunStorageKey(operationTarget), accepted.run.runId);
      await observeApplyRun(accepted.run, operationTarget, expectedGeneration);
      if (expectedGeneration !== targetGeneration.current) return;
      setReconnecting(false);
      await refetchReadiness();
    } catch (error) {
      if (expectedGeneration !== targetGeneration.current) return;
      setReconnecting(false);
      setApplyError(error instanceof ConnectError && error.code === Code.FailedPrecondition
        ? i18n.t("onboarding.readiness.applyRetryBlocked")
        : i18n.t("onboarding.readiness.applyError"));
    }
  };

  const cancel = async () => {
    if (!applyState || !isApplyRunActive(applyState.status)) return;
    setCancelling(true);
    setApplyError(null);
    const operationTarget = target;
    const expectedGeneration = targetGeneration.current;
    try {
      const response = await cancelApply(applyState.run_id, operationTarget);
      if (expectedGeneration === targetGeneration.current && response.run) setApplyState(applyRunView(response.run));
    } catch {
      if (expectedGeneration === targetGeneration.current) setApplyError(i18n.t("onboarding.readiness.cancelError"));
    } finally {
      if (expectedGeneration === targetGeneration.current) setCancelling(false);
    }
  };

  return { plan, planFetching, planError, refreshPlan: refetchPlan, applyState, applyError, reconnecting, cancelling, apply, cancel, applyRunLabel };
}
