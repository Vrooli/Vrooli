import { browserAccess } from "../lib/browserAccess";
import { selectors } from "../consts/selectors";
import { buildGoalBrief, validateGoalBrief } from "@vrooli/goal-brief";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  Bot,
  Check,
  ClipboardList,
  FolderOpen,
  Paperclip,
  Play,
  Rocket,
} from "lucide-react";
import { AgentLaunchForm, PermissionSheet, permissionSummary, normalizePermissionCatalog, normalizeRoleCatalog } from "@vrooli/agent-launch";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Label } from "./ui/label";
import { AttachmentPreviewList } from "./AttachmentPreviewList";
import { ScopePathsManager } from "./ScopePathsManager";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { useAttachments, type PersistedAttachment } from "../hooks/useAttachments";
import { usePersistedFormState } from "../hooks/usePersistedFormState";
import { overlayActions } from "../lib/overlayActions";
import { cn, networkAccessLabel, sandboxModeLabel } from "../lib/utils";
import {
  AGENT_LAUNCH_MODE,
  agentManagerLaunchSchema,
  browserPolicyHint,
  DEFAULT_MAX_TURNS,
  DEFAULT_TIMEOUT_MINUTES,
  permissionSheetFor,
  profileOptions,
  roleOptions,
  selectedRole,
  type LaunchValues,
} from "../features/agent-launch/launchSchema";
import type { RolePolicyCatalog } from "@vrooli/proto-types/agent-manager/v1/api/service_pb";
import type {
  AgentProfile,
  Run,
  RunFormData,
  Task,
  TaskFormData,
} from "../types";
import { ExecutionMode, RunMode, SandboxMode } from "../types";

interface QuickRunDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  profiles: AgentProfile[];
  rolePolicyCatalog?: RolePolicyCatalog;
  /** Raw desired-permission catalog; the shared form derives the plain-language sheet from it. */
  permissionCatalog?: unknown;
  defaultProjectRoot?: string;
  onCreateTask: (task: TaskFormData) => Promise<Task>;
  onCreateRun: (run: RunFormData) => Promise<Run>;
  onRunCreated?: (run: Run) => void;
}

interface AgentConfigData {
  mode: "profile" | "custom";
  profileId: string;
  roleRef: string;
  maxTurns: number | string;
  timeoutMinutes: number | string;
  runMode: RunMode;
  executionMode: ExecutionMode;
  skipPermissionPrompt: boolean;
  networkAccess: "default" | "none" | "localhost" | "full";
  extraFlags?: Record<string, string[]>;
}

type Step = 1 | 2 | 3;

const STEPS: { num: Step; label: string; icon: React.ReactNode }[] = [
  { num: 1, label: "Task", icon: <ClipboardList className="h-4 w-4" /> },
  { num: 2, label: "Agent", icon: <Bot className="h-4 w-4" /> },
  { num: 3, label: "Review", icon: <Rocket className="h-4 w-4" /> },
];

export function QuickRunDialog({
  open,
  onOpenChange,
  profiles,
  rolePolicyCatalog,
  permissionCatalog,
  defaultProjectRoot,
  onCreateTask,
  onCreateRun,
  onRunCreated,
}: QuickRunDialogProps) {
  const [currentStep, setCurrentStep, clearStepStorage] = usePersistedFormState<Step>("quick-run-step", 1);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { attachments, addAttachment, removeAttachment, clearAttachments, restoreAttachments, getPersistedAttachments, isUploading, getUploadedIds } = useAttachments();
  const imageInputRef = useRef<HTMLInputElement>(null);

  // Step 1: Task data
  const [taskData, setTaskData, clearTaskStorage] = usePersistedFormState<{
    title: string;
    description: string;
    projectRoot: string;
  }>("quick-run-task", {
    title: "",
    description: "",
    projectRoot: defaultProjectRoot ?? "",
  });
  const [scopePaths, setScopePaths, clearScopeStorage] = usePersistedFormState<string[]>("quick-run-scope", ["."]);
  const [briefDestination, setBriefDestination] = useState("");
  const [briefStance, setBriefStance] = useState("");
  const [briefCharter, setBriefCharter] = useState("");
  const goalBrief = buildGoalBrief({ destination: briefDestination, stance: briefStance, charterPath: briefCharter });
  const briefRequested = Boolean(briefDestination || briefStance || briefCharter);
  const briefErrors = briefRequested ? validateGoalBrief(goalBrief) : [];

  // Persisted attachment metadata
  const [persistedAttachments, setPersistedAttachments, clearAttachmentStorage] = usePersistedFormState<PersistedAttachment[]>("quick-run-attachments", []);

  // Restore attachments from localStorage on mount
  const attachmentsRestoredRef = useRef(false);
  useEffect(() => {
    if (!attachmentsRestoredRef.current && persistedAttachments.length > 0 && attachments.length === 0) {
      attachmentsRestoredRef.current = true;
      restoreAttachments(persistedAttachments);
    }
  }, [persistedAttachments, attachments.length, restoreAttachments]);

  // Persist attachment metadata whenever attachments change
  useEffect(() => {
    const uploaded = getPersistedAttachments();
    // Only update if there's a meaningful change to avoid infinite loops
    if (JSON.stringify(uploaded) !== JSON.stringify(persistedAttachments)) {
      setPersistedAttachments(uploaded);
    }
  }, [attachments]); // eslint-disable-line react-hooks/exhaustive-deps

  // Sync defaultProjectRoot when it arrives async (e.g. from health fetch)
  useEffect(() => {
    if (defaultProjectRoot && taskData.projectRoot === "") {
      setTaskData((prev) => ({ ...prev, projectRoot: defaultProjectRoot }));
    }
  }, [defaultProjectRoot]); // eslint-disable-line react-hooks/exhaustive-deps

  // Step 2: Agent config
  const [agentConfig, setAgentConfig, clearConfigStorage] = usePersistedFormState<AgentConfigData>("quick-run-config", {
    mode: "custom",
    profileId: "",
    roleRef: rolePolicyCatalog?.defaultRole || "code.default",
    maxTurns: DEFAULT_MAX_TURNS,
    timeoutMinutes: DEFAULT_TIMEOUT_MINUTES,
    runMode: RunMode.SANDBOXED,
    executionMode: ExecutionMode.CODEC_PIPE,
    skipPermissionPrompt: true,
    networkAccess: "default",
    extraFlags: {},
  });
  const [existingSandboxId, setExistingSandboxId, clearSandboxStorage] = usePersistedFormState("quick-run-sandbox", "");

  // Interactive execution is gated to non-protected (in-place) runs server-side
  // (domain.ValidateInteractiveRunMode). Surface the conflict inline so the
  // operator fixes it before submitting rather than only seeing the server
  // rejection. Only the custom-config path exposes an explicit run mode here.
  const interactiveProtectedConflict =
    agentConfig.mode === "custom" &&
    agentConfig.executionMode === ExecutionMode.INTERACTIVE &&
    agentConfig.runMode !== RunMode.IN_PLACE;

  const getSelectedProfile = (): AgentProfile | undefined => {
    return profiles.find((p) => p.id === agentConfig.profileId);
  };

  // The shared launch form reads plain strings; the run request still wants the
  // numeric enums, so one small adapter keeps both honest.
  const launchValues: LaunchValues = {
    mode: agentConfig.mode,
    profileId: agentConfig.profileId,
    roleRef: agentConfig.roleRef,
    maxTurns: agentConfig.maxTurns,
    timeoutMinutes: agentConfig.timeoutMinutes,
    runMode: String(agentConfig.runMode),
    executionMode: String(agentConfig.executionMode),
    skipPermissionPrompt: agentConfig.skipPermissionPrompt,
    networkAccess: agentConfig.networkAccess,
    existingSandboxId,
  };

  const normalizedRoleCatalog = normalizeRoleCatalog(rolePolicyCatalog ?? {});
  const normalizedPermissionCatalog = normalizePermissionCatalog(permissionCatalog ?? {});
  const launchSources = {
    profiles: profileOptions(profiles),
    roles: roleOptions(normalizedRoleCatalog),
    roleCatalog: normalizedRoleCatalog,
    permissionCatalog: normalizedPermissionCatalog,
    roleFieldId: "roleRef",
  };

  const activeRoleRef = agentConfig.mode === AGENT_LAUNCH_MODE.PROFILE ? (getSelectedProfile()?.roleRef ?? "") : agentConfig.roleRef;
  const launchPermissions = permissionSheetFor(launchValues, selectedRole(rolePolicyCatalog ?? {}, activeRoleRef), normalizedPermissionCatalog);
  const launchPermissionCounts = permissionSummary(launchPermissions);

  const handleLaunchValuesChange = useCallback((next: Record<string, unknown>) => {
    setAgentConfig((prev) => ({
      ...prev,
      mode: (next.mode as AgentConfigData["mode"]) ?? prev.mode,
      profileId: String(next.profileId ?? ""),
      roleRef: String(next.roleRef ?? ""),
      maxTurns: next.maxTurns as number | string,
      timeoutMinutes: next.timeoutMinutes as number | string,
      runMode: Number(next.runMode) as RunMode,
      executionMode: Number(next.executionMode) as ExecutionMode,
      skipPermissionPrompt: next.skipPermissionPrompt === true,
      networkAccess: (next.networkAccess as AgentConfigData["networkAccess"]) ?? "default",
    }));
    setExistingSandboxId(String(next.existingSandboxId ?? ""));
  }, [setAgentConfig, setExistingSandboxId]);

  const clearAllPersistedState = useCallback(() => {
    clearStepStorage();
    clearTaskStorage();
    clearScopeStorage();
    clearConfigStorage();
    clearSandboxStorage();
    clearAttachmentStorage();
    attachmentsRestoredRef.current = false;
  }, [clearStepStorage, clearTaskStorage, clearScopeStorage, clearConfigStorage, clearSandboxStorage, clearAttachmentStorage]);

  const resetForm = () => {
    setCurrentStep(1);
    setError(null);
    setExistingSandboxId("");
    clearAttachments();
    setTaskData({
      title: "",
      description: "",
      projectRoot: defaultProjectRoot ?? "",
    });
    setScopePaths(["."]);
    setBriefDestination("");
    setBriefStance("");
    setBriefCharter("");
    setAgentConfig({
      mode: "custom",
      profileId: "",
      roleRef: rolePolicyCatalog?.defaultRole || "code.default",
      maxTurns: DEFAULT_MAX_TURNS,
      timeoutMinutes: DEFAULT_TIMEOUT_MINUTES,
      runMode: RunMode.SANDBOXED,
      executionMode: ExecutionMode.CODEC_PIPE,
      skipPermissionPrompt: true,
      networkAccess: "default",
      extraFlags: {},
    });
    setPersistedAttachments([]);
    clearAllPersistedState();
  };

  const handleClose = useCallback(() => {
    // Only reset transient state — persisted draft is preserved for next open
    setError(null);
    setSubmitting(false);
    onOpenChange(false);
  }, [onOpenChange]);

  const canProceedStep1 = (): boolean => {
    // Project root is required; title auto-generated if empty
    return taskData.projectRoot.trim().length > 0;
  };

  const canProceedStep2 = (): boolean => {
    if (agentConfig.mode === "profile") {
      return agentConfig.profileId.length > 0;
    }
    return agentConfig.roleRef.trim().length > 0;
  };

  const handleNext = () => {
    if (currentStep === 1 && canProceedStep1()) {
      setCurrentStep(2);
    } else if (currentStep === 2 && canProceedStep2()) {
      setCurrentStep(3);
    }
  };

  const handleBack = () => {
    if (currentStep === 2) {
      setCurrentStep(1);
    } else if (currentStep === 3) {
      setCurrentStep(2);
    }
  };

  const handleStepClick = (step: Step) => {
    setCurrentStep(step);
  };

  const handleImageSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (file) {
      addAttachment(file);
      e.target.value = "";
    }
  };

  const generateTitle = useCallback((): string => {
    if (taskData.title.trim()) return taskData.title.trim();
    if (taskData.description.trim()) {
      const desc = taskData.description.trim();
      if (desc.length <= 60) return desc;
      const truncated = desc.slice(0, 60);
      const lastSpace = truncated.lastIndexOf(" ");
      return (lastSpace > 20 ? truncated.slice(0, lastSpace) : truncated) + "...";
    }
    const now = new Date();
    const pad = (n: number) => String(n).padStart(2, "0");
    return `Quick run ${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())} ${pad(now.getHours())}:${pad(now.getMinutes())}`;
  }, [taskData.title, taskData.description]);

  const handleStartRun = useCallback(async () => {
    if (briefRequested && briefErrors.length > 0) {
      setError(briefErrors[0] ?? "Complete the durable brief fields.");
      return;
    }
    if (interactiveProtectedConflict) {
      setError("Interactive execution is not available for sandboxed (protected) runs. Switch Run Mode to In-place, or use Codec-pipe.");
      return;
    }
    setSubmitting(true);
    setError(null);

    try {
      // Step 1: Create the task
      // Join scope paths with ":" for the backend (which expects a single string)
      // Empty array means "." (current directory / read-only)
      const scopePath = scopePaths.length > 0 ? scopePaths.join(":") : ".";
      const title = generateTitle();

      // Include uploaded image attachments as context attachments
      const uploadedIds = getUploadedIds();
      const imageAttachments = uploadedIds.map((id) => ({
        type: "image",
        attachment_id: id,
        label: "Uploaded image",
      }));

      const task = await onCreateTask({
        title,
        description: briefRequested ? goalBrief.message : (taskData.description || undefined),
        scopePath,
        projectRoot: taskData.projectRoot || undefined,
        ...(imageAttachments.length > 0 ? { contextAttachments: imageAttachments } : {}),
      });

      // Step 2: Create the run
      const runRequest: RunFormData = {
        taskId: task.id,
      };
      if (briefRequested) {
        runRequest.prompt = goalBrief.message;
        runRequest.until = goalBrief.kernel;
        runRequest.charterPath = briefCharter.trim();
      }

      if (agentConfig.mode === "profile") {
        runRequest.agentProfileId = agentConfig.profileId;
      } else {
        runRequest.roleRef = agentConfig.roleRef;
        runRequest.maxTurns = typeof agentConfig.maxTurns === "number" ? agentConfig.maxTurns : DEFAULT_MAX_TURNS;
        runRequest.timeoutMinutes = typeof agentConfig.timeoutMinutes === "number" ? agentConfig.timeoutMinutes : DEFAULT_TIMEOUT_MINUTES;
        runRequest.runMode = agentConfig.runMode;
        if (agentConfig.executionMode === ExecutionMode.INTERACTIVE) {
          runRequest.executionMode = ExecutionMode.INTERACTIVE;
        }
        runRequest.skipPermissionPrompt = agentConfig.skipPermissionPrompt;
        // Omitting the override keeps the runner local and lets the role
        // supply a separate isolated browser. An explicit limit applies to both.
        if (agentConfig.networkAccess !== "default") runRequest.networkAccess = agentConfig.networkAccess;
        if (agentConfig.extraFlags && Object.keys(agentConfig.extraFlags).length > 0) {
          runRequest.extraFlags = agentConfig.extraFlags;
        }
      }
      if (existingSandboxId.trim() !== "") {
        runRequest.existingSandboxId = existingSandboxId.trim();
      }

      const run = await onCreateRun(runRequest);

      // Success - reset form (clears localStorage draft), close dialog, and notify
      resetForm();
      onOpenChange(false);
      onRunCreated?.(run);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSubmitting(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [generateTitle, scopePaths, taskData, agentConfig, existingSandboxId, getUploadedIds, onCreateTask, onCreateRun, onRunCreated, onOpenChange, briefRequested, briefErrors, goalBrief, briefCharter]);

  // Ctrl+Enter shortcut to start run
  useEffect(() => {
    if (!open) return;
    const handler = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
        e.preventDefault();
        handleStartRun();
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [open, handleStartRun]);

  // The shared form owns the fields; these two blocks are the host's own
  // content that hangs off a group: the selected profile's recorded details,
  // and the run's inline warnings.
  const profileDetails = (() => {
    if (profiles.length === 0) {
      return (
        <div className="rounded-lg border border-dashed border-border p-6 text-center">
          <Bot className="mx-auto h-10 w-10 text-muted-foreground opacity-50" />
          <p className="mt-2 text-sm text-muted-foreground">
            No profiles available. Switch to Custom Config to configure the agent manually.
          </p>
        </div>
      );
    }
    const profile = getSelectedProfile();
    if (!profile) return null;
    const access = browserAccess(profile.features?.browserCapabilityJson);
    return (
      <div className="mt-4 rounded-lg border border-border bg-muted/30 p-4">
        <h4 className="text-sm font-medium mb-2">Profile Details</h4>
        <div className="space-y-2 text-sm">
          <div className="flex flex-wrap gap-2">
            <Badge variant="secondary">{profile.roleRef}</Badge>
            {profile.sandboxConfig?.mode != null && profile.sandboxConfig.mode !== SandboxMode.UNSPECIFIED && (
              <Badge variant="outline">Sandbox: {sandboxModeLabel(profile.sandboxConfig.mode)}</Badge>
            )}
            {profile.sandboxConfig?.manualReview && <Badge variant="outline">Manual Review</Badge>}
            {profile.networkAccess != null && <Badge variant="outline">Net: {networkAccessLabel(profile.networkAccess)}</Badge>}
            {access && <Badge variant="outline">{access.label}</Badge>}
          </div>
          {profile.description && <p className="text-muted-foreground">{profile.description}</p>}
          {access && (
            <p data-testid="quick-run-browser-access-summary" className="rounded-md border border-border bg-background px-3 py-2 text-xs">
              <span className="font-medium">Browser access: </span>{access.summary}
            </p>
          )}
        </div>
      </div>
    );
  })();

  const customConfigExtras = (
    <div className="space-y-2">
      {launchSources.roles.length === 0 && (
        <p className="text-xs text-destructive">Load a valid role policy catalog before creating a profile or custom run.</p>
      )}
      {interactiveProtectedConflict && (
        <p className="text-xs text-destructive" data-testid="interactive-protected-warning">
          Interactive execution is not available for sandboxed (protected) runs. Switch Run Mode to In-place, or use Codec-pipe.
        </p>
      )}
      <p className="rounded-md border border-border p-3 text-xs text-muted-foreground">{browserPolicyHint(agentConfig.networkAccess)}</p>
    </div>
  );

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={(isOpen) => !isOpen && handleClose()}
      title={<span className="flex items-center gap-2"><Play className="h-5 w-5 text-primary" />Quick Run</span>}
      closeLabel="Close"
      dismissAffordance="close"
      size="lg"
      testId="quick-run-dialog"
      panelClassName="sm:max-w-2xl"
      contentClassName="flex min-h-0 flex-col"
      subheader={<p className="px-4 py-2 text-sm text-muted-foreground">Create a task and start an agent run in one flow</p>}
      footer={(
        <div className="flex items-center justify-between gap-3">
          <OverlayActionBar className="flex-row-reverse" actions={currentStep < 3
            ? overlayActions(
                { id: "next", label: "Next", onSelect: () => { void handleNext(); }, disabled: (currentStep === 1 && !canProceedStep1()) || (currentStep === 2 && !canProceedStep2()), primary: true, testId: selectors.quickRun.next },
                { id: "start-run", label: submitting ? "Starting..." : "Start Run", onSelect: () => { void handleStartRun(); }, disabled: submitting || isUploading || !canProceedStep1(), testId: selectors.quickRun.start },
                ...(currentStep > 1 ? [{ id: "back", label: "Back", onSelect: handleBack, disabled: submitting }] : []),
              )
            : overlayActions(
                { id: "start-run", label: submitting ? "Starting..." : "Start Run", onSelect: () => { void handleStartRun(); }, disabled: submitting || isUploading, primary: true, testId: selectors.quickRun.start },
                ...(currentStep > 1 ? [{ id: "back", label: "Back", onSelect: handleBack, disabled: submitting }] : []),
              )} />
          <span className="text-xs text-muted-foreground hidden sm:inline">Ctrl+Enter</span>
        </div>
      )}
    >

        {/* Stepper */}
        <div className="flex items-center justify-center gap-2 py-4">
          {STEPS.map((step, index) => (
            <div key={step.num} className="flex items-center">
              <button
                type="button"
                onClick={() => handleStepClick(step.num)}
                className={cn(
                  "flex items-center gap-2 rounded-full px-4 py-2 text-sm font-medium transition-colors cursor-pointer",
                  currentStep === step.num
                    ? "bg-primary text-primary-foreground"
                    : currentStep > step.num
                    ? "bg-primary/20 text-primary hover:bg-primary/30"
                    : "bg-muted text-muted-foreground hover:bg-muted/80"
                )}
              >
                {currentStep > step.num ? (
                  <Check className="h-4 w-4" />
                ) : (
                  step.icon
                )}
                <span className="hidden sm:inline">{step.label}</span>
              </button>
              {index < STEPS.length - 1 && (
                <div
                  className={cn(
                    "mx-2 h-0.5 w-8 transition-colors",
                    currentStep > step.num ? "bg-primary" : "bg-muted"
                  )}
                />
              )}
            </div>
          ))}
        </div>

        <div className="min-h-[320px] overflow-y-auto px-4 pb-4">
          {error && (
            <div className="mb-4 rounded-lg border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              {error}
            </div>
          )}

          {/* Step 1: Task */}
          {currentStep === 1 && (
            <div className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="description">What should the agent do?</Label>
                <Textarea
                  id="description"
                  data-testid={selectors.quickRun.description}
                  value={taskData.description}
                  onChange={(e) =>
                    setTaskData({ ...taskData, description: e.target.value })
                  }
                  placeholder="Describe the task for the agent..."
                  rows={4}
                  autoFocus
                />
              </div>

              <details className="rounded-lg border border-border p-3">
                <summary className="cursor-pointer text-sm font-medium">Add a durable goal brief</summary>
                <p className="mt-2 text-xs text-muted-foreground">The shared harness goal author builds the full stance message and short native kernel. Review the task before the existing Start Run action.</p>
                <div className="mt-3 space-y-3">
                  <div className="space-y-1"><Label htmlFor="goal-destination">Verified destination</Label><Input id="goal-destination" value={briefDestination} onChange={(event) => setBriefDestination(event.target.value)} /></div>
                  <div className="space-y-1"><Label htmlFor="goal-stance">Exact operator stance</Label><Textarea id="goal-stance" value={briefStance} onChange={(event) => setBriefStance(event.target.value)} rows={2} /></div>
                  <div className="space-y-1"><Label htmlFor="goal-charter">Durable charter path</Label><Input id="goal-charter" value={briefCharter} onChange={(event) => setBriefCharter(event.target.value)} /></div>
                  {briefRequested && <div className="space-y-2 rounded bg-muted p-2 text-xs">
                    <div className="font-medium">Native goal kernel ({Array.from(goalBrief.kernel).length}/600)</div>
                    <p className="break-words">{goalBrief.kernel}</p>
                    <details><summary className="cursor-pointer">Full stance message</summary><pre className="mt-1 whitespace-pre-wrap break-words">{goalBrief.message}</pre></details>
                    {briefErrors.map((item) => <p key={item} className="text-destructive">{item}</p>)}
                  </div>}
                </div>
              </details>

              {/* Image attachments */}
              <div className="space-y-2">
                <label className="text-sm font-medium">Image Attachments</label>
                {attachments.length > 0 && (
                  <AttachmentPreviewList
                    attachments={attachments}
                    onRemove={removeAttachment}
                  />
                )}
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => imageInputRef.current?.click()}
                >
                  <Paperclip className="h-4 w-4 mr-2" />
                  Attach Image
                </Button>
                <input
                  ref={imageInputRef}
                  type="file"
                  accept="image/jpeg,image/png,image/gif,image/webp"
                  onChange={handleImageSelect}
                  className="hidden"
                />
              </div>

              <div className="space-y-2">
                <Label htmlFor="title">Task Title</Label>
                <Input
                  id="title"
                  data-testid={selectors.quickRun.title}
                  value={taskData.title}
                  onChange={(e) =>
                    setTaskData({ ...taskData, title: e.target.value })
                  }
                  placeholder={taskData.description ? generateTitle() : "Auto-generated from description"}
                />
                <p className="text-xs text-muted-foreground">
                  Leave blank to auto-generate from description
                </p>
              </div>

              <ScopePathsManager
                projectRootTestId={selectors.quickRun.projectRoot}
                projectRoot={taskData.projectRoot}
                onProjectRootChange={(value) =>
                  setTaskData({ ...taskData, projectRoot: value })
                }
                scopePaths={scopePaths}
                onScopePathsChange={setScopePaths}
                defaultProjectRoot={defaultProjectRoot}
                scopePathsHelp="Directories where the agent can make changes. Leave empty for read-only access."
              />

            </div>
          )}

          {/* Step 2: Agent Config — one shared, data-driven launch form. */}
          {currentStep === 2 && (
            <AgentLaunchForm
              testId="quick-run-agent-form"
              schema={agentManagerLaunchSchema}
              values={launchValues}
              onValuesChange={handleLaunchValuesChange}
              sources={launchSources}
              state="ready"
              showPermissions
              slots={{
                profile: profileDetails,
                custom: customConfigExtras,
              }}
            />
          )}

          {/* Step 3: Review */}
          {currentStep === 3 && (
            <div className="space-y-6">
              {/* Task Summary */}
              <div className="rounded-lg border border-border bg-card p-4">
                <div className="flex items-center gap-2 mb-3">
                  <ClipboardList className="h-4 w-4 text-primary" />
                  <h4 className="font-medium">Task</h4>
                </div>
                <div className="space-y-2 text-sm">
                  <div className="flex items-center gap-2">
                    <span className="text-muted-foreground">Title: </span>
                    <span className="font-medium">{generateTitle()}</span>
                    {!taskData.title.trim() && (
                      <Badge variant="outline" className="text-xs">auto-generated</Badge>
                    )}
                  </div>
                  {taskData.description && (
                    <div>
                      <span className="text-muted-foreground">Description: </span>
                      <span className="text-muted-foreground line-clamp-2">
                        {taskData.description}
                      </span>
                    </div>
                  )}
                  {taskData.projectRoot && (
                    <div className="flex items-center gap-1">
                      <FolderOpen className="h-3 w-3 text-muted-foreground" />
                      <span className="text-muted-foreground">Project Root: </span>
                      <code className="text-xs bg-muted px-1 py-0.5 rounded">
                        {taskData.projectRoot}
                      </code>
                    </div>
                  )}
                  <div>
                    <span className="text-muted-foreground">Scope Paths: </span>
                    {scopePaths.length > 0 ? (
                      <div className="flex flex-wrap gap-1 mt-1">
                        {scopePaths.map((path) => (
                          <code key={path} className="text-xs bg-muted px-1 py-0.5 rounded">
                            {path}
                          </code>
                        ))}
                      </div>
                    ) : (
                      <span className="text-xs text-muted-foreground italic">Read-only (no write access)</span>
                    )}
                  </div>
                  {attachments.length > 0 && (
                    <div className="flex items-center gap-1">
                      <Paperclip className="h-3 w-3 text-muted-foreground" />
                      <span className="text-muted-foreground">Attachments: </span>
                      <span>{attachments.length} image{attachments.length !== 1 ? "s" : ""}</span>
                      {isUploading && (
                        <Badge variant="outline" className="text-xs">uploading...</Badge>
                      )}
                    </div>
                  )}
                </div>
              </div>

              {/* Agent Summary */}
              <div className="rounded-lg border border-border bg-card p-4">
                <div className="flex items-center gap-2 mb-3">
                  <Bot className="h-4 w-4 text-primary" />
                  <h4 className="font-medium">Agent Configuration</h4>
                </div>
                <div className="space-y-2 text-sm">
                  {agentConfig.mode === "profile" ? (
                    <>
                      <div>
                        <span className="text-muted-foreground">Mode: </span>
                        <Badge variant="secondary">Using Profile</Badge>
                      </div>
                      {(() => {
                        const profile = getSelectedProfile();
                        if (!profile) return null;
                        const access = browserAccess(profile.features?.browserCapabilityJson);
                        return (
                          <>
                            <div>
                              <span className="text-muted-foreground">Profile: </span>
                              <span className="font-medium">{profile.name}</span>
                            </div>
                            <div className="flex flex-wrap gap-2 mt-2">
                              <Badge variant="outline">{profile.roleRef}</Badge>
                              {profile.sandboxConfig?.mode != null && profile.sandboxConfig.mode !== SandboxMode.UNSPECIFIED && (
                                <Badge variant="outline">Sandbox: {sandboxModeLabel(profile.sandboxConfig.mode)}</Badge>
                              )}
                              {profile.sandboxConfig?.manualReview && (
                                <Badge variant="outline">Manual Review</Badge>
                              )}
                              {profile.networkAccess != null && (
                                <Badge variant="outline">Net: {networkAccessLabel(profile.networkAccess)}</Badge>
                              )}
                              {access && <Badge variant="outline">{access.label}</Badge>}
                              {profile.extraFlags && Object.entries(profile.extraFlags).map(([rt, flagList]) =>
                                flagList.flags?.map((flag, i) => (
                                  <Badge key={`${rt}-${i}`} variant="outline">{rt}: {flag}</Badge>
                                ))
                              )}
                            </div>
                            {access && (
                              <p data-testid="quick-run-browser-access-summary" className="mt-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
                                <span className="font-medium">Browser access: </span>{access.summary}
                              </p>
                            )}
                          </>
                        );
                      })()}
                    </>
                  ) : (
                    <>
                      <div>
                        <span className="text-muted-foreground">Mode: </span>
                        <Badge variant="secondary">Custom Config</Badge>
                      </div>
                      <div className="flex flex-wrap gap-2 mt-2">
                        <Badge variant="outline">{agentConfig.roleRef}</Badge>
                        <Badge variant="outline">
                          {agentConfig.runMode === RunMode.SANDBOXED
                            ? "Sandboxed"
                            : "In-place"}
                        </Badge>
                        <Badge variant="outline">
                          Max {agentConfig.maxTurns || DEFAULT_MAX_TURNS} turns
                        </Badge>
                        <Badge variant="outline">
                          {agentConfig.timeoutMinutes || DEFAULT_TIMEOUT_MINUTES}min timeout
                        </Badge>
                        {agentConfig.extraFlags && Object.entries(agentConfig.extraFlags).map(([rt, flags]) =>
                          flags.map((flag, i) => (
                            <Badge key={`${rt}-${i}`} variant="outline">{rt}: {flag}</Badge>
                          ))
                        )}
                      </div>
                      <p className="mt-2 text-xs text-muted-foreground">{browserPolicyHint(agentConfig.networkAccess)}</p>
                    </>
                  )}
                  {existingSandboxId.trim() !== "" && (
                    <div className="flex items-center gap-1">
                      <span className="text-muted-foreground">Sandbox: </span>
                      <code className="text-xs bg-muted px-1 py-0.5 rounded">
                        {existingSandboxId.trim()}
                      </code>
                    </div>
                  )}
                </div>
              </div>

              {/* The permission story, from the same catalogs the run uses. */}
              <PermissionSheet
                title="What this run may do"
                description="Derived from the active coding-role and desired-permission catalogs. The run cannot act beyond this."
                statements={launchPermissions}
                counts={launchPermissionCounts}
                testId="quick-run-permissions"
              />

              <div className="rounded-lg border border-primary/50 bg-primary/5 p-4">
                <p className="text-sm text-center">
                  Ready to start the agent run. Click{" "}
                  <span className="font-medium text-primary">Start Run</span> to
                  begin.
                </p>
              </div>
            </div>
          )}
        </div>
    </ResponsiveDialog>
  );
}
