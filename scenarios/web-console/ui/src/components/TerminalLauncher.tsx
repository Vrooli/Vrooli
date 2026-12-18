// DOC: docs/reference/configuration.md#launcher-shortcuts
// DOC: docs/internal/SEAMS.md#1-entry-presentation
/** Workspace home. Keep session configuration and launch policy in one place. */
import horizonWide from "./launcher/horizon-wide.webp";
import horizonPhone from "./launcher/horizon-phone.webp";
import { useModelReturn } from "./launcher/useModelReturn";
import type { ModelDraft } from "./launcher/modelReturn";
import ModelPicker from "./launcher/ModelPicker";
import { priceSummary, routeLimitDisclosure } from "./launcher/modelFacts";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { ProjectPicker } from "./launcher/ProjectPicker";
import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { ArrowRight, Bot, Terminal, Users, ChevronDown, Layers, ChevronRight, Cpu, FolderOpen, SlidersHorizontal, Loader2, MoreHorizontal, TriangleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert } from "@vrooli/react-component-library/Alert/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { strings } from "../consts/strings";
import type { ErrorInfo } from "../lib/errors";
import type { ShortcutEntry } from "../consts/shortcuts";
import type { InstallOutcome } from "../api/capabilities";
import { BACKEND_OPTIONS } from "../consts/backend-options";
import { POLICY_OPTIONS, policyKey, parsePolicySelection } from "../consts/policy-options";
import { formatTokens } from "../lib/localeFormat";
import type { AgentLaunchIntent, BackendID, BackendOption, ExpirationPolicy, PolicyMode } from "../api/sessions";
import type { TargetCatalog, TerminalTarget } from "../api/targets";
import { useContextCompactionStore } from "../stores/useContextCompactionStore";
import type { TabGroupMeta } from "../stores/useWorkspaceStore";
import { AgentRail, AgentRailHeader } from "./launcher/AgentRail";
import { buildAgentGrid, cardLaunches, cardSelectable, defaultAgentID, mergeAgentOrder, orderAgents, readyAgentKey } from "./launcher/agentGrid";
import { harnessAction, harnessNeedsAction, harnessState } from "./launcher/agentStatus";
import GroupModePanel, { type GroupCreationRequest } from "./launcher/GroupModePanel";
import { HarnessSettings } from "./launcher/HarnessSettings";
import { RemoteAIConsentSettings } from "./launcher/RemoteAIConsentSettings";
import { LaunchExtras } from "./launcher/LaunchExtras";
import MachinePicker from "./launcher/MachinePicker";
import { ManageAgents, type ManagePage } from "./launcher/ManageAgents";
import type { ArchiveRepair } from "./launcher/useArchiveRepair";
import { ShellPanel } from "./launcher/ShellPanel";
import { useAgentInstalls } from "./launcher/useAgentInstalls";
import { useAgentPreferences } from "./launcher/useAgentPreferences";
import { useAgentUpdates } from "./launcher/useAgentUpdates";
import { useAgentUsage } from "./launcher/useAgentUsage";
import { useBillingAccount } from "./launcher/useBillingAccount";
import { useEffectiveShortcuts } from "./launcher/useEffectiveShortcuts";
import { declaredWindowsFor, useHarnesses } from "./launcher/useHarnesses";
import { readStoredChoice, writeStoredChoice, roleChoiceKey, choiceBlocked, modelLabel, usageModelChoice, useModelPolicy } from "./launcher/useModelPolicy";
import UsageModeSheet from "./launcher/UsageModeSheet";
import ErrorBanner from "./ErrorBanner";
import { useUsageMode } from "./launcher/useUsageMode";
import { reservedUsageRows } from "./launcher/usageWindows";

export type { TerminalTarget } from "../api/targets";

// [REQ:P0-006a] Terminal Launch Flow UI
// [REQ:P0-006b] Configurable Shortcut Entries
// [REQ:P1-002b] Shortcut Profile Management UI
// [REQ:P1-013a] Remote target catalog and readiness

export interface LaunchOptions {
  command?: string;
  backend?: BackendID;
  policy?: { mode: PolicyMode; duration?: string };
  target?: TerminalTarget;
  workingDir?: string;
  businessAccountId?: string;
  /** Settings for an agent launch. The server composes them onto `command`. */
  agentLaunch?: AgentLaunchIntent;
}

interface TerminalLauncherProps {
  repair?: ArchiveRepair | null;
  open: boolean;
  onClose: () => void;
  folders?: readonly { target: string; path: string }[];
  onLaunch: (options: LaunchOptions) => void;
  /**
   * Every group the operator has, so the destination control can offer them.
   * Passing the list (rather than reading the store here) keeps the dialog a
   * pure component the tests can drive.
   */
  groups?: TabGroupMeta[];
  /**
   * The group this launcher was opened for — set when it was opened from a
   * group header's add control. Before this existed the pending group lived
   * in a ref the dialog never saw, so the dialog was structurally incapable
   * of stating its own destination.
   */
  pendingGroupId?: string | null;
  /** Change the destination from inside the dialog. */
  onDestinationChange?: (groupId: string | null) => void;
  /** Create a group by typing a name that matches none. Resolves to its id. */
  onCreateGroup?: (name: string) => Promise<string | null>;
  /** The appearance a new session will receive, named before launch. */
  appearance?: { headerColor: string; themeId: string; fontSize: number };
  /** Select a machine when the launcher was opened from its fleet card. */
  initialTarget?: TerminalTarget;
  /**
   * Create a whole group and its roles in one action.
   *
   * When absent the dialog offers no group mode, so a caller that has not
   * wired the handler cannot show a control that would do nothing.
   */
  onCreateGroupFromRoles?: (request: GroupCreationRequest) => void;
  shortcuts?: ShortcutEntry[];
  isCreating?: boolean;
  createError?: ErrorInfo | null;
  onDismissCreateError?: () => void;
  onRetryCreateError?: () => void;
  defaultBackend?: BackendID;
  defaultPolicy?: ExpirationPolicy;
  availableBackends?: BackendOption[];
  availableTargets?: TerminalTarget[];
  targetCatalog?: TargetCatalog;
  targetsLoading?: boolean;
  onAgentChange?: (target: string) => Promise<void>;
  onRefreshTargets?: () => void | Promise<void>;
  /** Opens the machines surface, which owns linking and permissions. */
  onOpenAccount?: () => void;
  settingsOpen?: boolean;
  accountWorkspace?: string | null;
  onResumeAccount?: (target: TerminalTarget) => void;
  onOpenMachines?: (action: "link" | "manage") => void;
  /**
   * Starts the governed install action for a missing capability. Returning the
   * promise lets Manage show progress for the whole run rather than flashing a
   * state the operator cannot read.
   */
  onInstallCapability?: (capabilityID: string, target: TerminalTarget) => Promise<InstallOutcome>;
  /** Opens the shortcut editor, which owns the agent list this grid renders. */
  onEditShortcuts?: () => void;
  /** Opens the template editor, which owns the saved group recipes. */
  onEditTemplates?: () => void;
}

type SessionType = "agent" | "shell" | "group";

const EMPTY_IDS: readonly string[] = [];

export default function TerminalLauncher({
  open,
  folders = [],
  repair,
  onLaunch,
  shortcuts: shortcutsProp,
  isCreating = false,
  createError,
  onDismissCreateError,
  onRetryCreateError,
  defaultBackend = "standard",
  defaultPolicy,
  availableBackends,
  availableTargets = [],
  targetCatalog,
  targetsLoading = false,
  onRefreshTargets,
  onAgentChange,
  onOpenAccount, settingsOpen, accountWorkspace, onResumeAccount, onOpenMachines,
  onInstallCapability,
  onEditShortcuts,
  onEditTemplates,
  groups = [],
  pendingGroupId = null,
  onDestinationChange,
  onCreateGroup,
  appearance,
  onCreateGroupFromRoles,
  initialTarget,
}: TerminalLauncherProps) {
  const { t, i18n } = useTranslation();
  const [panel, setPanel] = useState<"project" | "agent" | "options" | "model" | "options-model" | "sources" | null>(null);
  const picking = panel === "model" || panel === "sources" || panel === "options-model";
  const [restored, setRestored] = useState<ModelDraft>();
  const closePicker = () => { setRestored(undefined); setPanel(panel === "options-model" ? "options" : null); };
  const modelButton = useRef<HTMLButtonElement>(null);
  const [preferredType, setSessionType] = useState<SessionType>(() => {
    const saved = readStoredChoice("wc-launcher-type");
    return saved === "shell" || saved === "group" ? saved : "agent";
  });
  const sessionType = preferredType === "group" && !onCreateGroupFromRoles ? "agent" : preferredType;
  const [customCommand, setCustomCommand] = useState("");
  const [directories, setDirectories] = useState<Record<string, string>>({});
  const [preferences, setPreferences] = useState<Record<string, string>>({});
  function remember(key: string, value: string) {
    setPreferences(previous => ({ ...previous, [key]: value }));
    writeStoredChoice(key, value);
  }
  const recall = (key: string) => preferences[key] ?? readStoredChoice(key);
  const [selectedTarget, setSelectedTarget] = useState(initialTarget?.id ?? "local");
  // The destination is dialog state, seeded from the caller's pending group.
  // Seeding rather than mirroring is deliberate: once the operator changes it
  // here, a re-render from the caller must not silently move it back.
  const [destinationGroupId, setDestinationGroupId] = useState<string | null>(pendingGroupId);
  const [pickedShortcut, setPickedShortcut] = useState<{ target: string; agent: string; command: string } | null>(null);
  // Per launch only: never stored, so neither can be left on for the next session.
  const [stepLimitInput, setStepLimitInput] = useState("");
  useEffect(() => { if (!open) setStepLimitInput(""); }, [open]);
  const [modelSettings, setModelSettings] = useState<{ identity: string; fullPower: boolean } | null>(null);
  const [usageSheet, setUsageSheet] = useState<{ agentId?: string } | null>(null);
  const [managePage, setManagePage] = useState<ManagePage>(null);
  const [footerHost, setFooterHost] = useState<HTMLElement | null>(null);
  const manageButton = useRef<HTMLButtonElement>(null);


  useEffect(() => {
    if (!open) {
      setPanel(null);
      setRestored(undefined);
      setPickedShortcut(null);
      setModelSettings(null);
      setCustomCommand("");
      setManagePage(null);
      return;
    }
    setDestinationGroupId(pendingGroupId);
    setSelectedTarget(initialTarget?.id ?? "local");
    setManagePage(null);
  }, [initialTarget?.id, open, pendingGroupId]);

  const agentModeOpen = open && sessionType === "agent";
  // Agent and Shell share the same profile throughout a drawer visit.
  const { shortcuts, profileId, loading: shortcutsLoading } = useEffectiveShortcuts(open, shortcutsProp);
  const agentPreferences = useAgentPreferences(open && sessionType !== "shell" && !shortcutsProp && profileId !== null, profileId);
  const prefs = agentPreferences.preferences;
  const hiddenAgentIds = prefs?.hiddenAgentIds ?? EMPTY_IDS;

  const catalogTargets = targetCatalog?.targets ?? availableTargets;
  const targets = useMemo(() => {
    const catalogWithInitial = initialTarget && !catalogTargets.some((target) => target.id === initialTarget.id)
      ? [...catalogTargets, initialTarget]
      : catalogTargets;
    const local = catalogWithInitial.find((target) => target.id === "local") ?? {
      id: "local",
      kind: "local" as const,
      label: t(strings.terminalLauncher.thisMachine),
      available: true,
      state: "dispatchable" as const,
      status: "LOCAL",
      online: true,
    };
    return [local, ...catalogWithInitial.filter((target) => target.id !== "local")] as [TerminalTarget, ...TerminalTarget[]];
  }, [catalogTargets, initialTarget, t]);
  const selected = repair ? targets[0] : targets.find((target) => target.id === selectedTarget) ?? targets[0];

  useEffect(() => {
    if (!targets.some((target) => target.id === selectedTarget)) setSelectedTarget(targets[0].id);
  }, [selectedTarget, targets]);

  const backends = availableBackends
    ? BACKEND_OPTIONS.filter((backend) => availableBackends.some((available) => available.id === backend.id && available.available))
    : BACKEND_OPTIONS;
  const noBackendAvailable = backends.length === 0;
  const backendUnavailableReason = availableBackends?.find((backend) => !backend.available)?.reason || t(strings.terminalLauncher.noBackend);
  const launchBlocked = Boolean(settingsOpen) || isCreating || !selected.available || noBackendAvailable;

  const installAgent = useCallback(async (agentID: string): Promise<InstallOutcome> => {
    if (!onInstallCapability) return { status: "unconfirmed" };
    return onInstallCapability(agentID, selected);
  }, [onInstallCapability, selected]);
  const folderKey = "wc-launcher-folder:" + selected.id;
  const workingDir = directories[selected.id] ?? readStoredChoice(folderKey) ?? "";
  const agentKey = "wc-launcher-agent:" + selected.id;
  const installs = useAgentInstalls(selected.id, onInstallCapability ? installAgent : undefined, readyAgentKey(selected.readiness));
  const grid = useMemo(() => buildAgentGrid({ readiness: selected.readiness, shortcuts, installing: installs.installing }), [installs.installing, selected.readiness, shortcuts]);
  const agents = useMemo(() => orderAgents(grid.agents, { orderMode: prefs?.orderMode, orderedAgentIds: prefs?.orderedAgentIds, lastLaunchedAt: prefs?.lastLaunchedAt }), [grid.agents, prefs?.lastLaunchedAt, prefs?.orderMode, prefs?.orderedAgentIds]);
  const railCards = useMemo(() => shortcutsLoading ? [] : agents.filter((card) => cardLaunches(card) && !hiddenAgentIds.includes(card.agentID)), [agents, hiddenAgentIds, shortcutsLoading]);
  const offered = useMemo(() => railCards.filter((card) => cardSelectable(card, selected.kind)), [railCards, selected.kind]);

  // A harness is always selected. Nothing is stored for the default, so a hidden
  // pick falls back on its own, and last-launched applies once preferences arrive.
  const primaryCard = offered.find((card) => card.agentID === recall(agentKey))
    ?? offered.find((card) => card.agentID === defaultAgentID(offered, prefs?.lastLaunchedAt))
    ?? null;
  const selectedAgentId = primaryCard?.agentID ?? null;
  const settingsKey = JSON.stringify([selected.id, sessionType, sessionType === "agent" ? selectedAgentId : null]);
  const backendKey = "wc-launcher-backend:" + settingsKey;
  const policyPrefKey = "wc-launcher-policy:" + settingsKey;
  const selectedBackend = backends.find(item => item.id === recall(backendKey))?.id ?? defaultBackend;
  const selectedPolicyKey = POLICY_OPTIONS.map(item => policyKey(item.mode, item.duration)).find(key => key === recall(policyPrefKey))
    ?? (defaultPolicy ? policyKey(defaultPolicy.mode, defaultPolicy.duration) : "never");
  const shortcut = pickedShortcut?.target === selected.id && pickedShortcut.agent === selectedAgentId
    ? primaryCard?.shortcuts?.find((entry) => entry.command === pickedShortcut.command)
    : undefined;
  const selectedCard = primaryCard && shortcut
    ? { ...primaryCard, command: shortcut.command, description: shortcut.description }
    : primaryCard;

  const harnesses = useHarnesses(agentModeOpen, selected.id);
  const harness = selectedAgentId ? harnesses.harnesses[selectedAgentId] : undefined;
  const declaredWindows = useCallback((agentId: string) => declaredWindowsFor(harnesses, agentId), [harnesses]);

  const usageState = useAgentUsage(agentModeOpen && selected.available, selected.id, railCards.map((card) => card.agentID).join(","));
  const updateState = useAgentUpdates((agentModeOpen || Boolean(repair)) && selected.available, selected.id, agents.filter((card) => card.state !== "not-applicable").map((card) => card.agentID).join(","), onAgentChange);

  const reportedSlots = reservedUsageRows(railCards.map((card) => declaredWindows(card.agentID)), railCards.map((card) => usageState.usages[card.agentID]));
  // Resolving descriptors or hiding a card must not shrink the rail under a
  // thumb. A new drawer visit or machine can begin with its own row budget.
  const [usageSpace, setUsageSpace] = useState({ targetId: selected.id, open, slots: reportedSlots });
  const slots = usageSpace.targetId === selected.id && usageSpace.open === open ? Math.max(usageSpace.slots, reportedSlots) : reportedSlots;
  if (slots !== usageSpace.slots || usageSpace.targetId !== selected.id || usageSpace.open !== open) setUsageSpace({ targetId: selected.id, open, slots });
  const needsAction = useCallback((agentId: string) => {
    const card = agents.find((item) => item.agentID === agentId);
    const state = card && harnessState(card, updateState.updates[agentId], updateState.loading);
    return state !== undefined && harnessNeedsAction(state) && (state !== "update_ready" || harnessAction(state, updateState.updates[agentId]) === "update");
  }, [agents, updateState.loading, updateState.updates]);
  const actionCount = agents.filter((card) => needsAction(card.agentID)).length;

  const [billingAccountId, setBillingAccountId] = useState("");
  const model = useModelPolicy(agentModeOpen, selectedAgentId, selected.id, selectedCard?.command ?? "", billingAccountId);
  const ownerCreditCapDefault = model.selectedChoice?.applicableLimit?.defaultValue;
  const billing = useBillingAccount(model.billingProbeReady, billingAccountId, setBillingAccountId,
    ownerCreditCapDefault === undefined ? undefined : Number(ownerCreditCapDefault),
    model.usesVrooliCredits ? model.selectedChoice?.applicableLimit?.options.map(Number) : undefined);
  // Refresh stale catalogs as soon as the selected local harness is known. The
  // control plane admits this derived-data refresh through the same-origin UI;
  // failures leave cached choices visible and the explicit retry available.
  const { run: runUpdate, runs: updateRuns } = updateState;
  const autoRefreshIdentity = useRef("");
  const autoRefreshWasOpen = useRef(false);
  const autoRefreshSession = useRef(0);
  if (agentModeOpen && !autoRefreshWasOpen.current) autoRefreshSession.current += 1;
  autoRefreshWasOpen.current = agentModeOpen;
  useEffect(() => {
    const policy = model.policy;
    if (!agentModeOpen || !selected.available || selected.kind !== "local" || !selectedAgentId
      || !policy?.catalogStale || model.literal || policy.operatorCommand
      || updateRuns[selectedAgentId]?.phase === "running") return;
    const identity = JSON.stringify([autoRefreshSession.current, selected.id, selectedAgentId]);
    if (autoRefreshIdentity.current === identity) return;
    autoRefreshIdentity.current = identity;
    void runUpdate(selectedAgentId, "refresh_catalog").then(model.reload);
  }, [agentModeOpen, model.literal, model.policy, model.reload, selected.available, selected.id, selected.kind, selectedAgentId, runUpdate, updateRuns]);
  const currentModelSettings = modelSettings?.identity === model.identity ? modelSettings : undefined;
  const fullPower = !model.explicitChoice && (currentModelSettings?.fullPower ?? false);
  const setFullPower = (value: boolean) => { setModelSettings({ identity: model.identity, fullPower: value }); };

  // The mode file belongs to this machine, so it is only shown for local launches.
  const usageMode = useUsageMode(open && selected.kind === "local");
  const saveAgent = selected.kind === "local" ? usageMode.state.agents.find((agent) => agent.agentId === selectedAgentId) : undefined;
  // Only a Save mode lowers the model; a Learn comparison has no settings and is shown in the sheet.
  const saveMode = usageMode.state.modes.find((mode) => mode.kind !== "learn" && mode.id === saveAgent?.modeId);

  // A usage mode reports the launch name; the list knows what to call it.
  const modeModel = model.loading || model.failed ? undefined : fullPower ? saveAgent?.usualModel : saveAgent?.model;
  const modeChoice = usageModelChoice(model, modeModel);
  const effectiveChoice = model.explicitChoice ?? (modeModel ? modeChoice : model.selectedChoice);
  const restoreModel = useCallback((draft: ModelDraft, options: boolean) => {
    setRestored(draft);
    model.rememberRoute();
    setPanel(options ? "options-model" : "model");
  }, [model.rememberRoute]);
  const accountReturn = useModelReturn({
    workspace: accountWorkspace, open, settingsOpen, targets: targetsLoading ? undefined : targets,
    context: JSON.stringify([accountWorkspace, selected.id, workingDir, selectedAgentId, selectedCard?.command, profileId, destinationGroupId]),
    ready: agentModeOpen && !shortcutsLoading && !agentPreferences.busy,
    reopen: onResumeAccount, restore: restoreModel, reload: model.reload,
  });
  const routeChanged = accountReturn.recovering || model.needsReview(effectiveChoice);
  const modelBlocked = routeChanged || !model.literal && Boolean(effectiveChoice && choiceBlocked(effectiveChoice));
  const effectiveModelName = effectiveChoice?.displayName ?? modeModel;
  const tuning = model.tuning(model.literal ? undefined : effectiveChoice);
  const appliedLimit = tuning.contextLimit;
  const setContextLimit = (value: number | null) => {
    if (effectiveChoice) model.setTuning(effectiveChoice, { ...tuning, contextLimit: value });
  };
  // A dead button must say what is missing. Conditions are ordered by what the
  // operator can change first; busy states keep their own label instead.
  const stepLimit = selectedAgentId === "opencode" && !model.literal && stepLimitInput ? Number(stepLimitInput) : undefined;
  const invalidStepLimit = stepLimit !== undefined && (!Number.isInteger(stepLimit) || stepLimit < 1 || stepLimit > 2147483647);
  const launchReason = (() => {
    if (sessionType === "group" || isCreating) return undefined;
    if (!selected.available) return selected.recovery_action ? `${t(strings.terminalLauncher.targetUnavailable)} ${selected.recovery_action}` : t(strings.terminalLauncher.targetUnavailable);
    if (noBackendAvailable) return backendUnavailableReason;
    if (sessionType !== "agent") return undefined;
    if (shortcutsLoading) return t(strings.app.loading);
    if (!selectedCard) return t(strings.terminalLauncher.launchChooseAgent);
    if (invalidStepLimit) return t("launcher.invalidStepLimit", "Enter a whole number between 1 and 2,147,483,647 for the step limit.");
    if (model.loading) return t(strings.terminalLauncher.launchModelLoading);
    if (model.usesVrooliCredits && billing.blocked) return t(strings.terminalLauncher.launchBillingBlocked);
    if (effectiveChoice && choiceBlocked(effectiveChoice)) return t(strings.terminalLauncher.routeLimitMissingBlocksMetered);
    if (routeChanged) return t("launcher.reviewModel", "Your model or source changed. Choose a model before starting.");
    if (modelBlocked) return t(strings.terminalLauncher.launchModelBlocked);
    return undefined;
  })();

  const destinationGroup = groups.find((group) => group.id === destinationGroupId) ?? null;
  const changeDestination = useCallback((groupId: string | null) => {
    setDestinationGroupId(groupId);
    onDestinationChange?.(groupId);
  }, [onDestinationChange]);
  const createDestination = useCallback((name: string) => {
    if (!onCreateGroup) return;
    // Server-first: the backend mints the id, then the dialog adopts it.
    // Fabricating one here would produce a destination that does not exist.
    void onCreateGroup(name).then((groupId) => {
      if (groupId) changeDestination(groupId);
    });
  }, [changeDestination, onCreateGroup]);

  const buildLaunchOptions = (command?: string, agentLaunch?: AgentLaunchIntent): LaunchOptions => ({
    command,
    target: selected,
    workingDir: workingDir.trim() || undefined,
    backend: selectedBackend !== defaultBackend ? selectedBackend : undefined,
    policy: parsePolicySelection(selectedPolicyKey) ?? undefined,
    businessAccountId: sessionType === "agent" && model.usesVrooliCredits ? billing.accountId || undefined : undefined,
    agentLaunch,
  });

  // A workspace sign-in or model selection never authorizes spending.
  // Invalidate the review if its route, payer or session inputs change.
  const [review, setReview] = useState<string>();
  const paid = agentModeOpen && !model.literal && effectiveChoice && (effectiveChoice.metered || model.usesVrooliCredits)
    ? effectiveChoice : undefined;
  const payer = model.usesVrooliCredits ? billing.accounts.find(item => item.id === billing.accountId) : undefined;
  const cost = paid && (payer
    ? [payer.display_name, t(strings.terminalLauncher.routeLimitCreditsCap, { maximum: new Intl.NumberFormat(i18n.resolvedLanguage).format(billing.maxCredits) })].join(" · ")
    : [priceSummary(paid, i18n.resolvedLanguage), routeLimitDisclosure(paid, t, i18n.resolvedLanguage)].filter(Boolean).join(" · "));
  const reviewKey = paid && !launchBlocked && !modelBlocked && !model.loading && !invalidStepLimit
    && (!model.usesVrooliCredits || !billing.blocked)
    ? JSON.stringify([model.identity, selected.id, workingDir, destinationGroupId, roleChoiceKey(paid),
      paid.launchModel, paid.routeKind, payer?.id, cost, tuning, stepLimit, selectedBackend, selectedPolicyKey])
    : undefined;
  useEffect(() => {
    if (review !== reviewKey) setReview(undefined);
  }, [review, reviewKey]);

  // The launch carries what was chosen and the server composes the command. A
  // command the operator wrote stays literal, so nothing is sent with it.
  const launchAgent = (approval?: string) => {
    if (!selectedCard || launchBlocked || invalidStepLimit || (model.usesVrooliCredits && billing.blocked) || modelBlocked || model.loading) return;
    if (approval !== undefined && (approval !== review || approval !== reviewKey)) return;
    if (paid && !approval) {
      setReview(reviewKey);
      return;
    }
    setReview(undefined);
    // A stale metered default is replaced by a launchable choice. Name that
    // replacement on the launch, or the server would compose the paused default
    // from the policy and defeat the block.
    const replacement = model.explicitChoice || modeModel ? undefined : model.fallbackChoice;
    // Name the resolved default explicitly too: a bare runner command can pick
    // a different local model from its own config than the one shown here.
    const selectedWithoutMode = modeModel ? undefined : model.selectedChoice;
    const chosenModel = model.failed ? undefined : paid ? paid.model : fullPower ? saveAgent?.usualModel : model.explicitChoice?.model ?? selectedWithoutMode?.model ?? replacement?.model;
    const chosenProvider = paid ? paid.source : tuning.effort ? effectiveChoice?.source : fullPower ? modeChoice?.source : model.explicitChoice?.source ?? selectedWithoutMode?.source ?? replacement?.source;
    const hasSettings = !model.literal && (chosenModel !== undefined || tuning.effort || appliedLimit !== null || stepLimit !== undefined);
    onLaunch(buildLaunchOptions(selectedCard.command, hasSettings ? {
      agent_id: selectedCard.agentID,
      model: tuning.effort ? effectiveChoice?.model : chosenModel,
      reasoning_effort: tuning.effort || undefined,
      provider: chosenProvider,
      max_credits: model.usesVrooliCredits ? billing.maxCredits : undefined,
      context_limit_tokens: appliedLimit ?? undefined,
      step_limit: stepLimit,
    } : undefined));
    agentPreferences.recordLaunch(selectedCard.agentID);
  };
  const launchShell = () => {
    if (launchBlocked) return;
    onLaunch(buildLaunchOptions(customCommand.trim() || undefined));
    setCustomCommand("");
  };

  // A harness is already selected, so Enter launches it unless focus is on a control.
  const onDrawerKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Enter" || event.target !== event.currentTarget || launchBlocked) return;
    if (sessionType === "agent") launchAgent();
    else if (sessionType === "shell") launchShell();
  };

  const catalogMessage = targetCatalog?.status === "unconfigured"
    ? t(strings.terminalLauncher.unconfigured)
    : targetCatalog?.status === "configured-empty"
      ? t(strings.terminalLauncher.configuredEmpty)
      : targetCatalog?.status === "registry-error"
        ? t(strings.terminalLauncher.registryError)
        : targetCatalog?.message;

  const locale = i18n.resolvedLanguage;
  const sourceButton = useRef<HTMLButtonElement>(null);
  const openAccount = onOpenAccount && ((draft?: ModelDraft) => {
    model.rememberRoute(effectiveChoice);
    accountReturn.suspend(selected.id, draft, panel === "options-model");
    onOpenAccount();
  });
  const summaryParts: string[] = [];
  if (sessionType === "shell") summaryParts.push(t(strings.terminalLauncher.summaryNoAgent));
  else {
    if (model.literal) summaryParts.push(t(strings.terminalLauncher.modelSetByCommand));
    if (tuning.effort) summaryParts.push(t(strings.terminalLauncher.modelPickerEffort, { effort: tuning.effort }));
    if (appliedLimit !== null) summaryParts.push(t(strings.launcher.summaryCompacts, { limit: formatTokens(appliedLimit, locale) }));
    if (saveAgent?.model && !model.literal && !fullPower && !model.explicitChoice) summaryParts.push(t(strings.launcher.summarySaving));
  }
  if (destinationGroup) summaryParts.push(destinationGroup.name);

  const machineControl = targetsLoading && targets.length <= 1 ? (
        <div data-testid="launcher-target-loading" className="flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-wc-default bg-wc-surface-input px-3 text-[13px] text-wc-text-muted">
          <Loader2 className="h-3.5 w-3.5 animate-spin text-wc-accent motion-reduce:animate-none" aria-hidden />
          {t(strings.terminalLauncher.loadingTargets)}
        </div>
      ) : (
        <MachinePicker targets={targets} selectedId={selected.id} onSelect={setSelectedTarget} onOpenMachines={onOpenMachines} catalogMessage={catalogMessage}
          catalogRecovery={targetCatalog?.recovery_action} onRefresh={onRefreshTargets} refreshing={targetsLoading} />
      );
  const headerActions = (
    <div className="flex items-center gap-1.5">
      {machineControl}
      {sessionType === "agent" && selected.kind === "local" && (
        <Menu>
          {/* The trigger's own button styling is for labelled triggers; this one
              wears the library's icon button, shaped like the machine control beside it. */}
          <MenuTrigger {...{ asChild: true }} data-testid="launcher-overflow">
            <IconButton aria-label={t(strings.terminalLauncher.moreActions)} shape="rounded" size="lg">
              <MoreHorizontal aria-hidden />
            </IconButton>
          </MenuTrigger>
          <MenuContent>
            <MenuItem onSelect={() => { useContextCompactionStore.getState().show(); }}>{t(strings.launcher.compactIdleOpen)}</MenuItem>
            {usageMode.state.agents.length > 0 && <MenuItem onSelect={() => { setUsageSheet({}); }}>{t(strings.launcher.usageModeSettings)}</MenuItem>}
          </MenuContent>
        </Menu>
      )}
    </div>
  );

  const sessionTypes: { id: SessionType; icon: React.ReactNode; label: string }[] = [
    { id: "agent", icon: <Bot />, label: t(strings.terminalLauncher.typeAgent) },
    { id: "shell", icon: <Terminal />, label: t(strings.terminalLauncher.typeShell) },
  ];
  if (onCreateGroupFromRoles) sessionTypes.push({ id: "group", icon: <Users />, label: t(strings.terminalLauncher.typeGroup) });
  const typeTabs = <Tabs mode="controlled" ariaLabel={t(strings.terminalLauncher.sessionType)}
    items={sessionTypes} active={sessionType} itemTestId={id => "launcher-mode-" + id}
    onChange={id => { const item = sessionTypes.find(entry => entry.id === id); if (item) { setPanel(null); setSessionType(item.id); writeStoredChoice("wc-launcher-type", item.id); } }} />;

  const alerts = ((sessionType === "agent" && noBackendAvailable) || (!selected.available)) && (
    <div className="grid gap-2 px-4 pt-2">
      {noBackendAvailable && (
        <div data-testid="launcher-no-backend"><Alert tone="danger" title={backendUnavailableReason} /></div>
      )}
      {!selected.available && (
        <p data-testid="launcher-target-unavailable" className="flex items-start gap-2 text-xs text-amber-300">
          <TriangleAlert className="mt-px h-3.5 w-3.5 shrink-0" aria-hidden />
          <span>
            {t(strings.terminalLauncher.targetUnavailable)}
            {(selected.recovery_action ?? selected.failure_rung) && <span className="text-amber-200/70"> · {selected.recovery_action ?? selected.failure_rung}</span>}
          </span>
        </p>
      )}
    </div>
  );

  const agentChoice = shortcutsLoading ? <p role="status">{t(strings.app.loading)}</p> : (
    <section aria-labelledby="launcher-agents-heading">
      <AgentRailHeader actionCount={actionCount} onManage={() => { setManagePage("list"); }} manageRef={manageButton} />
      {railCards.length > 0
        ? <AgentRail cards={railCards} targetKind={selected.kind} selectedAgentId={selectedAgentId} onSelect={id => { remember(agentKey, id); }} disabled={launchBlocked} usages={usageState.usages} usageLoading={usageState.loading} slots={slots} declaredWindows={declaredWindows} needsAction={needsAction} />
        : <p data-testid="launcher-no-agents" className="mx-4 rounded-xl border border-dashed border-wc-default px-3 py-6 text-center text-sm text-wc-text-muted">{t(strings.launcher.noAgentsShown)}</p>}
    </section>
  );

  const settings = selectedCard ? (
    <HarnessSettings onBrowseModel={() => { setPanel("options-model"); }} onShortcut={(command) => { setPickedShortcut({ target: selected.id, agent: selectedCard.agentID, command }); }} card={selectedCard} harness={harness} harnessKnown={harnesses.known} model={model} effectiveChoice={effectiveChoice} effectiveModelName={effectiveModelName}
      limit={appliedLimit} onLimit={setContextLimit} stepLimitInput={stepLimitInput} onStepLimitInput={setStepLimitInput} saveAgent={saveAgent} saveMode={saveMode} canControlUsage={usageMode.state.canControl} usageBusy={usageMode.busy} usageError={usageMode.error}
      onStartSave={() => { if (selectedAgentId) setUsageSheet({ agentId: selectedAgentId }); }} onEndSave={(id) => { void usageMode.end(id); }}
      fullPower={fullPower} onFullPower={setFullPower} billing={billing} onOpenDetail={() => { if (selectedAgentId) setManagePage({ agentId: selectedAgentId }); }}
      refresh={{ run: selectedAgentId && updateState.runs[selectedAgentId]?.action === "refresh_catalog" ? updateState.runs[selectedAgentId] : undefined, start: () => { if (selectedAgentId) void updateState.run(selectedAgentId, "refresh_catalog").then(model.reload); } }} />
  ) : null;

  const shellPanel = <ShellPanel command={customCommand} onCommand={setCustomCommand} onSubmit={launchShell} shortcuts={grid.commands} disabled={launchBlocked}
    onShortcut={(command) => { onLaunch(buildLaunchOptions(command)); }} />;
  const groupPanel = onCreateGroupFromRoles ? (
    <GroupModePanel machine={machineControl} agents={offered} targetId={selected.id} open={open} onCreate={onCreateGroupFromRoles} isCreating={isCreating} disabled={!selected.available || noBackendAvailable} footerHost={footerHost} machineLabel={selected.label} onEditTemplates={onEditTemplates} />
  ) : null;

  const extras = sessionType === "group" ? null : (
    <LaunchExtras groups={groups} destinationGroupId={destinationGroupId} onDestination={changeDestination} onCreateDestination={createDestination} appearance={appearance}
      backends={backends} backend={selectedBackend} onBackend={value => { remember(backendKey, value); }} policyKey={selectedPolicyKey} onPolicyKey={value => { remember(policyPrefKey, value); }} />
  );

  const disabled = launchBlocked || (sessionType === "agent" && (!selectedCard || invalidStepLimit || (model.usesVrooliCredits && billing.blocked) || modelBlocked || model.loading));

  const createErrorNotice = createError && (
    <div className="px-4 pb-3">
      <ErrorBanner error={createError} onDismiss={onDismissCreateError} onRetry={onRetryCreateError} />
    </div>
  );

  const manager = (
      <ManageAgents page={repair ? { agentId: repair.agentId } : managePage}
        onPage={repair ? repair.onClose : setManagePage}
        returnLabel={repair ? t(strings.archiveDrawer.title) : undefined}
        returnFocusRef={repair?.trigger ?? manageButton} target={selected} cards={agents}
        preferences={shortcutsProp ? null : agentPreferences}
        onOrder={(ids) => { if (prefs) void agentPreferences.update({ orderedAgentIds: mergeAgentOrder(prefs.orderedAgentIds, ids) }); }}
        onVisibility={(id, hide) => {
          if (!prefs) return;
          const others = prefs.hiddenAgentIds.filter((item) => item !== id);
          void agentPreferences.update({ hiddenAgentIds: hide ? [...others, id] : others });
        }}
        updates={updateState} usages={usageState.usages} usageLoading={usageState.loading} declaredWindows={declaredWindows} installs={installs} canInstall={Boolean(onInstallCapability)} onEditShortcuts={onEditShortcuts} />
  );
  if (repair) return manager;

  if (!open) return null;
  const agent = sessionType === "agent";
  const project = t("launcher.project", "Project");
  const agentTitle = t("launcher.codingAgent", "Coding agent");
  const options = t("launcher.options", "Options");
  const modelTitle = t("launcher.modelLabel", "Model");
  const browse = agent && !model.literal && model.selectable && (!harness || harness.supportsModelSelection);
  const sourceChoice = effectiveChoice ?? model.defaultChoice;

  const paths = [...new Set(folders.filter(f => f.target === selected.id).map(f => f.path))];
  const row = (Icon: typeof Bot, title: string, value: string, target: NonNullable<typeof panel>) => (
    <button type="button" data-testid={"launcher-open-" + (Icon === Cpu ? "model" : target)} ref={Icon === Cpu ? modelButton : undefined} onClick={() => { setPanel(target); }}
      className="flex min-h-14 w-full items-center gap-3 border-b border-wc-default py-3 text-start text-sm hover:text-wc-accent md:min-h-16 md:text-base">
      <Icon aria-hidden className="size-5 shrink-0 text-wc-text-muted" />
      <span className="shrink-0">{title}</span>
      <span className="ms-auto min-w-0 break-words text-end font-semibold">{value}</span>
      <ChevronRight aria-hidden className="size-4 shrink-0" />
    </button>
  );
  return (
    <main data-testid="terminal-launcher" tabIndex={-1} onKeyDown={onDrawerKeyDown} className="wc-rcl-theme flex min-h-full flex-col bg-wc-surface-base">
      <picture>
        <source media="(max-width: 767px)" srcSet={horizonPhone} />
        <img alt="" src={horizonWide} style={{ maskImage: "linear-gradient(black 74%, transparent)" }} className={sessionType === "group" ? "block h-[clamp(6rem,16dvh,11rem)] w-full object-cover" : "block h-[clamp(8rem,26dvh,16rem)] w-full object-cover md:h-[clamp(10rem,34dvh,26rem)]"} />
      </picture>
      <div className="relative mx-auto -mt-2 w-full max-w-[49rem] px-5 md:-mt-6 md:px-10">
        <h1 className="mb-4 text-[clamp(1.8rem,8.7vw,3.5rem)] leading-[1.12] tracking-[-0.04em] md:mb-6" style={{fontFamily:"Georgia, serif", fontWeight:400}}>
          {t("launcher.welcome", "Where shall we begin?")}
        </h1>
        {typeTabs}
        {createErrorNotice}
        {alerts}
        {sessionType !== "group" && row(FolderOpen, project, workingDir.split(/[\\/]/).filter(Boolean).pop() || workingDir || t("launcher.defaultFolder", "Default folder"), "project")}
        {agent && <>
          {row(Bot, agentTitle, selectedCard?.label ?? (shortcutsLoading ? t(strings.app.loading) : t(strings.terminalLauncher.launchChooseAgent)), "agent")}
          {selectedCard && row(Cpu, modelTitle, model.loading ? t(strings.app.loading) : model.literal ? t(strings.terminalLauncher.modelSetByCommand) : effectiveModelName ?? t(strings.terminalLauncher.summaryDefaultModel), browse || routeChanged ? "model" : "options")}
        </>}
        {sessionType === "shell" && shellPanel}
        {sessionType === "group" ? groupPanel : <>
          <div className="mt-3 flex flex-wrap items-center gap-2 text-sm text-wc-text-muted" data-testid="launcher-summary">
            {panel !== "options" && machineControl}
            {browse && sourceChoice && <button ref={sourceButton} type="button" data-testid="launcher-open-sources" aria-haspopup="dialog"
              onClick={() => { setPanel("sources"); }}
              className="inline-flex min-h-11 max-w-full items-center gap-2 rounded-[var(--radius-control)] border border-wc-default bg-wc-surface-input px-3 text-[13px] font-medium text-wc-text-primary hover:border-wc-accent">
              <Layers aria-hidden className="size-4 shrink-0 text-wc-text-muted" />
              <span className="break-words">{sourceChoice.sourceLabel || sourceChoice.source}</span>
              <ChevronDown aria-hidden className="size-3.5 shrink-0 text-wc-text-muted" />
            </button>}
            {summaryParts.length > 0 && <p className="w-full">{summaryParts.join(" · ")}</p>}
          </div>
          {disabled && launchReason && <p role="status" data-testid="launcher-disabled-reason" className="mt-2 text-sm text-wc-warning">{launchReason}</p>}
        </>}
      </div>
      <div className="sticky bottom-0 z-10 mt-auto bg-wc-surface-base">
        {sessionType === "group" ? <div className="mx-auto max-w-[49rem] px-5 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))] md:px-10 md:pb-8" ref={setFooterHost} /> :
          <div className="mx-auto flex w-full max-w-[49rem] items-center gap-4 px-5 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] md:px-10 md:pb-8">
            <Button data-testid="launcher-options" variant="ghost" onClick={() => { setPanel("options"); }}><span className="inline-flex items-center gap-2"><SlidersHorizontal className="size-4" />{options}</span></Button>
            <Button size="lg" className="min-h-12 flex-1" data-testid="launcher-submit-selection" disabled={disabled} onClick={agent ? () => { launchAgent(); } : launchShell}>
              <span className="inline-flex items-center gap-2">{isCreating ? t(strings.terminalLauncher.creating) : t("launcher.startSession", "Start session")}<ArrowRight className="size-4" /></span>
            </Button>
          </div>}
      </div>
      <ResponsiveDialog testId="launcher-details" open={panel !== null && !picking && !settingsOpen} onClose={() => { setPanel(null); }}
        title={panel === "agent" ? agentTitle : panel === "project" ? project : options}
        closeLabel={t(strings.terminalLauncher.closeAriaLabel)} avoidKeyboard panelClassName="wc-rcl-theme">
        <div className="space-y-5 p-4">
          {panel === "agent" ? <>{agentChoice}<Button className="w-full" onClick={() => { setPanel(null); }}>{t("launcher.done", "Done")}</Button></> : panel === "project" ? <ProjectPicker key={selected.id} local={selected.kind === "local"} current={workingDir} recent={paths} choose={path => {
              writeStoredChoice(folderKey, path);
              setDirectories(prev => ({...prev, [selected.id]:path}));
              setPanel(null);
            }} /> : panel === "options" && <>
            {headerActions}
            {agent && <>{settings}<RemoteAIConsentSettings /></>}
            {extras}
          </>}
        </div>
      </ResponsiveDialog>
      {picking && <ModelPicker restored={restored} key={JSON.stringify([selected.id, selectedAgentId, selectedCard?.command])} startWithSources={panel === "sources"} onOpenAccount={openAccount} tuning={model.tuning} setTuning={model.setTuning} open={!settingsOpen} onClose={closePicker} loading={model.loading} unavailable={!browse} onRetry={model.reload} returnFocusRef={panel === "sources" ? sourceButton : modelButton}
        choices={model.choices} selected={effectiveChoice ?? model.defaultChoice}
        onSelect={choice => {
          model.choose(roleChoiceKey(choice));
          closePicker();
        }} />}
      {paid && review && review === reviewKey && (
        <AlertDialog open title={t("launcher.reviewPaidSession", "Review metered session")}
          description={[paid.displayName || paid.model, paid.sourceLabel || paid.source, selected.label, cost].filter(Boolean).join(" · ")}
          cancelLabel={t("launcher.cancelPaidSession", "Cancel")}
          confirmLabel={t("launcher.startPaidSession", "Start")}
          onCancel={() => { setReview(undefined); }}
          onConfirm={() => { launchAgent(review); }} />
      )}
      <UsageModeSheet open={usageSheet !== null} initialAgentId={usageSheet?.agentId} modelName={(id) => modelLabel(model, id) ?? id} onClose={() => { setUsageSheet(null); }} usageMode={usageMode} />
      {manager}
    </main>
  );
}
