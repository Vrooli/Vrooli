import { Code, ConnectError } from "@connectrpc/connect";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { GetRoleModelChoicesResponse, RoleModelChoice } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import { LimitKind, RouteKind } from "@vrooli/proto-types/web-console/v1/modelselection/model_selection_pb";
import { modelSelectionClient } from "../../api/modelSelection";
import { contextLimitRecord } from "../../api/usageMode";
import { logActionFailure } from "../../lib/errors";

export const VROOLI_CREDITS_SOURCE = "vrooli-credits";

export function roleChoiceKey(choice: RoleModelChoice): string {
  return JSON.stringify([choice.source, choice.model]);
}

export function hasOwnerEnforcedLimit(choice: RoleModelChoice): boolean {
  const limit = choice.applicableLimit;
  if (!limit) return false;
  if (limit.kind === LimitKind.SELECTABLE_CREDITS_CAP) return limit.maxValue > 0 && limit.options.length > 0 && limit.options.includes(limit.defaultValue);
  if (limit.kind === LimitKind.OWNER_ENFORCED_VALUE) return limit.maxValue > 0 && Boolean(limit.unit.trim());
  return !choice.metered && limit.kind === LimitKind.NO_MONETARY_SPEND;
}

/** A metered choice bills per use, so it cannot be chosen from a list past its freshness budget. */
export function choiceBlocked(choice: RoleModelChoice, stale: boolean): boolean {
  // An unclassified source is not safe to launch even when the catalog failed
  // to mark it metered: absence of owner metadata is not a no-cost route.
  if (choice.routeKind === RouteKind.UNSPECIFIED) return true;
  if (!choice.metered) return false;
  if (!hasOwnerEnforcedLimit(choice)) return true;
  return stale && !choice.policyCurrent;
}

/** The options a model offers, largest first. None may exceed its window. */
export function limitOptions(choice: RoleModelChoice | undefined): number[] {
  if (!choice) return [];
  return contextLimitRecord({
    contextWindowTokens: choice.contextWindowTokens,
    contextLimitOptions: choice.contextLimitTokens,
  }).offeredCompactionPoints ?? [];
}

/** The last explicit model choice is a device preference, not catalog state. */
const choiceStorageKey = (targetId: string, agentId: string) => `wc-launcher-model-choice:${targetId}:${agentId}`;

function readStoredChoice(key: string): string | null {
  try { return localStorage.getItem(key); } catch { return null; }
}

function writeStoredChoice(key: string, value: string | null) {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    // A blocked storage write only costs the preference, never the launch.
  }
}

/** The selected harness's model list and the operator's choice from it, per launch. */
export function useModelPolicy(open: boolean, agentId: string | null, targetId: string, launchCommand: string, businessAccountId = "") {
  const [revision, setRevision] = useState(0);
  // `open` alone cannot distinguish two sessions with the same selection.
  // Advance during the first render of each open so the prior resolved policy
  // is unusable before effects start the new request.
  const wasOpen = useRef(false);
  const openSession = useRef(0);
  const basePolicy = useRef<{ identity: string; sourceConfigurationSupported: boolean; literal: boolean }>();
  if (open && !wasOpen.current) openSession.current += 1;
  wasOpen.current = open;
  const baseIdentity = JSON.stringify([open, openSession.current, agentId, targetId, launchCommand]);
  const requestIdentity = JSON.stringify([baseIdentity, businessAccountId, revision]);
  const [resolved, setResolved] = useState<{
    identity: string;
    policy: GetRoleModelChoicesResponse | null;
    explicitKey: string | null;
    failed: boolean;
  } | null>(null);
  const storageKey = agentId ? choiceStorageKey(targetId, agentId) : "";
  // State from a previous request must become unusable in the render that
  // changes harness, target, command, drawer state, or refresh revision.
  const current = resolved?.identity === requestIdentity ? resolved : undefined;
  const policy = current?.policy ?? null;
  const explicitKey = current?.explicitKey ?? null;
  const failed = current?.failed ?? false;
  const loading = open && Boolean(agentId) && !current;

  useEffect(() => {
    if (!open || !agentId) return;
    const controller = new AbortController();
    const { signal } = controller;
    const read = async () => {
      for (let attempt = 0; ; attempt += 1) {
        try {
          signal.throwIfAborted();
          return await modelSelectionClient.getRoleModelChoices({ agentId, targetId, launchCommand, businessAccountId }, { signal });
        } catch (error) {
          const failure = ConnectError.from(error);
          const transient = failure.code === Code.Unavailable || (failure.code === Code.Unknown && /failed to fetch|network.*(changed|error)|networkerror/i.test(failure.message));
          if (signal.aborted || attempt >= 2 || !transient) throw error;
          await new Promise((resolve) => setTimeout(resolve, 250 * (attempt + 1)));
        }
      }
    };
    void read()
      .then((response) => {
        if (signal.aborted) return;
        basePolicy.current = { identity: baseIdentity, sourceConfigurationSupported: response.sourceConfigurationSupported, literal: response.commandLiteral };
        // Keep an unmatched preference distinct from a first launch. Resolve
        // only against the current catalog before displaying or sending it.
        const explicitKey = storageKey ? readStoredChoice(storageKey) : null;
        setResolved({ identity: requestIdentity, policy: response, explicitKey, failed: false });
      })
      .catch((cause: unknown) => {
        if (signal.aborted) return;
        logActionFailure("launcher.model_choices.list", cause, { resource_id: agentId });
        setResolved({ identity: requestIdentity, policy: null, explicitKey: null, failed: true });
      });
    return () => controller.abort();
  }, [agentId, baseIdentity, businessAccountId, launchCommand, open, requestIdentity, storageKey, targetId]);

  const choose = useCallback((key: string | null) => {
    setResolved((previous) => previous?.identity === requestIdentity
      ? { ...previous, explicitKey: key }
      : previous);
    if (storageKey) writeStoredChoice(storageKey, key);
  }, [requestIdentity, storageKey]);

  const choices = useMemo(() => policy?.choices ?? [], [policy]);
  const stale = Boolean(policy && (policy.catalogStale || policy.policyStatus === "stale"));
  // Ready and stale both offer the list: a stale list warns rather than hides (LD-2).
  const selectable = Boolean(policy && (policy.policyStatus === "ready" || policy.policyStatus === "stale") && choices.length > 0 && policy.modelFlag);
  const declaredDefault = choices.find((choice) => choice.isDefault && choice.source !== VROOLI_CREDITS_SOURCE)
    ?? choices.find((choice) => choice.source !== VROOLI_CREDITS_SOURCE);
  // A stale list pauses metered choices. When the declared default is one of
  // them, leaving it selected dead-ends the launch: the button is disabled even
  // though the agent itself is ready, and only a metered option was offered.
  // Fall back to the first choice that can still launch so the operator can
  // start the agent; an operator's own saved choice is never replaced.
  const defaultBlocked = Boolean(declaredDefault && choiceBlocked(declaredDefault, stale));
  const fallbackChoice = defaultBlocked
    ? choices.find((choice) => choice.source !== VROOLI_CREDITS_SOURCE && !choiceBlocked(choice, stale))
    : undefined;
  const defaultChoice = fallbackChoice ?? declaredDefault;
  const explicitChoice = explicitKey === null ? undefined : choices.find((choice) => roleChoiceKey(choice) === explicitKey);
  const selectedChoice = explicitChoice ?? defaultChoice;
  const sources = useMemo(() => [...new Set(choices.map((choice) => choice.source))], [choices]);

  return {
    identity: requestIdentity,
    policy, loading, failed, choices, sources, stale, selectable,
    declaredDefault, defaultBlocked, fallbackChoice, defaultChoice, explicitChoice, selectedChoice,
    savedRouteUnavailable: selectable && !policy?.commandLiteral && Boolean(explicitKey && !explicitChoice),
    choose,
    usesVrooliCredits: open && !policy?.commandLiteral && selectedChoice?.source === VROOLI_CREDITS_SOURCE,
    /** The command runs as written, so no setting here can reach it. */
    literal: Boolean(policy?.commandLiteral),
    billingProbeReady: open && targetId === "local" && basePolicy.current?.identity === baseIdentity
      && basePolicy.current.sourceConfigurationSupported && !basePolicy.current.literal,
    /** Reads the list again, after a refresh. */
    reload: () => { setRevision((value) => value + 1); },
  };
}

export type ModelPolicyController = ReturnType<typeof useModelPolicy>;

/** Usage modes name a model without a provider. Match the server's preference
 * for unmetered routes. Account credits always require an explicit selection. */
export function usageModelChoice(model: ModelPolicyController, id: string | undefined) {
  if (!id) return undefined;
  const offers = model.choices.filter(choice => choice.model === id && choice.source !== VROOLI_CREDITS_SOURCE);
  return offers.find(choice => !choice.metered) ?? offers[0];
}

/** A name for a model a usage mode reports, from the list when the list knows it. */
export function modelLabel(model: ModelPolicyController, catalogId: string | undefined): string | undefined {
  if (!catalogId) return undefined;
  return usageModelChoice(model, catalogId)?.displayName ?? catalogId;
}
