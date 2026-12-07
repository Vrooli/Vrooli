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
  Settings2,
} from "lucide-react";
import { Badge } from "./ui/badge";
import { Button } from "@vrooli/react-component-library/Button/2";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Input } from "@vrooli/react-component-library/Input/1.3.6";
import { Label } from "./ui/label";
import { RoleSelector } from "./RoleSelector";
import { AttachmentPreview } from "./AttachmentPreview";
import { ScopePathsManager } from "./ScopePathsManager";
import { Tabs as RclTabs } from "@vrooli/react-component-library/Tabs/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1.1.1";
import { useAttachments, type PersistedAttachment } from "../hooks/useAttachments";
import { usePersistedFormState } from "../hooks/usePersistedFormState";
import { overlayActions } from "../lib/overlayActions";
import { cn, networkAccessLabel, sandboxModeLabel } from "../lib/utils";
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
  defaultProjectRoot?: string;
  onCreateTask: (task: TaskFormData) => Promise<Task>;
  onCreateRun: (run: RunFormData) => Promise<Run>;
  onRunCreated?: (run: Run) => void;
}

const DEFAULT_MAX_TURNS = 500;
const DEFAULT_TIMEOUT_MINUTES = 120;

interface AgentConfigData {
  mode: "profile" | "custom";
  profileId: string;
  roleRef: string;
  maxTurns: number | string;
  timeoutMinutes: number | string;
  runMode: RunMode;
  executionMode: ExecutionMode;
  skipPermissionPrompt: boolean;
  networkAccess: "none" | "localhost" | "full";
  features?: {
    enableBrowser?: boolean;
  };
  extraFlags?: Record<string, string[]>;
}

type Step = 1 | 2 | 3;

const STEPS: { num: Step; label: string; icon: React.ReactNode }[] = [
  { num: 1, label: "Task", icon: <ClipboardList className="h-4 w-4" /> },
  { num: 2, label: "Agent", icon: <Bot className="h-4 w-4" /> },
  { num: 3, label: "Review", icon: <Rocket className="h-4 w-4" /> },
];

function browserAccessSummary(profile: AgentProfile): string | null {
  const raw = profile.features?.browserCapabilityJson?.trim();
  if (!raw) return null;
  try {
    const capability = JSON.parse(raw) as {
      enabled?: boolean;
      mode?: string;
      permissions?: { level?: string; allowedOrigins?: unknown; requireApprovalFor?: unknown; view?: boolean; control?: boolean };
      budget?: { sessionMinutes?: number; actions?: number; bytes?: number };
    };
    if (capability.enabled !== true) return null;
    const permissions = capability.permissions;
    if (!permissions) return "Configured browser access; permission details unavailable";
    const origins = Array.isArray(permissions.allowedOrigins)
      ? permissions.allowedOrigins.filter((origin): origin is string => typeof origin === "string" && origin.trim() !== "")
      : [];
    const access = permissions.level === "act" && permissions.control
      ? "observe and act"
      : permissions.view ? "observe" : "view disabled";
    const approval = permissions.level !== "act" || !permissions.control
      ? "browser actions disabled"
      : Array.isArray(permissions.requireApprovalFor) && permissions.requireApprovalFor.includes("control")
        ? "browser actions require approval"
        : "browser actions need no per-action approval";
    const originScope = origins.length ? origins.join(", ") : "no allowed origins";
    const minutes = capability.budget?.sessionMinutes;
    const actions = capability.budget?.actions;
    const bytes = capability.budget?.bytes;
    const dataLimit = typeof bytes !== "number" || !Number.isFinite(bytes)
      ? "data limit unavailable"
      : bytes >= 1024 * 1024
        ? `${(bytes / (1024 * 1024)).toFixed(bytes % (1024 * 1024) === 0 ? 0 : 1)} MiB`
        : `${new Intl.NumberFormat().format(bytes)} bytes`;
    return `${access} · ${capability.mode ?? "browser"} · ${originScope} · ${approval} · ${minutes ?? "?"} min · ${actions ?? "?"} actions · ${dataLimit}`;
  } catch {
    return "Configured browser access; permission details unavailable";
  }
}

export function QuickRunDialog({
  open,
  onOpenChange,
  profiles,
  rolePolicyCatalog,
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
    networkAccess: "localhost",
    features: { enableBrowser: false },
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
      networkAccess: "localhost",
      features: { enableBrowser: false },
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
        runRequest.networkAccess = agentConfig.networkAccess;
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
                  <AttachmentPreview
                    attachments={attachments}
                    onRemove={removeAttachment}
                    isUploading={isUploading}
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

          {/* Step 2: Agent Config */}
          {currentStep === 2 && (
            <div className="space-y-4">
              <RclTabs
                mode="controlled"
                active={agentConfig.mode}
                onChange={(selection) => {
                  const mode = typeof selection === "string" ? selection : selection.id;
                  if (mode === "profile" || mode === "custom") {
                    setAgentConfig({ ...agentConfig, mode });
                  }
                }}
                ariaLabel="Agent configuration mode"
                density="compact"
                variant="segmented"
                items={[
                  { id: "profile", label: "Use Profile", icon: <Settings2 className="h-4 w-4" /> },
                  { id: "custom", label: "Custom Config", icon: <Bot className="h-4 w-4" /> },
                ]}
                testId="quick-run-config-tabs"
                panels={{
                  profile: <div className="mt-4 space-y-4">
                  {profiles.length === 0 ? (
                    <div className="rounded-lg border border-dashed border-border p-6 text-center">
                      <Bot className="mx-auto h-10 w-10 text-muted-foreground opacity-50" />
                      <p className="mt-2 text-sm text-muted-foreground">
                        No profiles available. Switch to Custom Config to
                        configure the agent manually.
                      </p>
                    </div>
                  ) : (
                    <div className="space-y-2">
                      <Label htmlFor="profile">Agent Profile *</Label>
                      <select
                        id="profile"
                        value={agentConfig.profileId}
                        onChange={(e) =>
                          setAgentConfig({
                            ...agentConfig,
                            profileId: e.target.value,
                          })
                        }
                        className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                      >
                        <option value="">Select a profile...</option>
                        {profiles.map((profile) => (
                          <option key={profile.id} value={profile.id}>
                            {profile.name} ({profile.roleRef})
                          </option>
                        ))}
                      </select>

                      {agentConfig.profileId && (
                        <div className="mt-4 rounded-lg border border-border bg-muted/30 p-4">
                          <h4 className="text-sm font-medium mb-2">
                            Profile Details
                          </h4>
                          {(() => {
                            const profile = getSelectedProfile();
                            if (!profile) return null;
                            return (
                              <div className="space-y-2 text-sm">
                                <div className="flex flex-wrap gap-2">
                                  <Badge variant="secondary">{profile.roleRef}</Badge>
                                  {profile.sandboxConfig?.mode != null && profile.sandboxConfig.mode !== SandboxMode.UNSPECIFIED && (
                                    <Badge variant="outline">Sandbox: {sandboxModeLabel(profile.sandboxConfig.mode)}</Badge>
                                  )}
                                  {profile.sandboxConfig?.manualReview && (
                                    <Badge variant="outline">Manual Review</Badge>
                                  )}
                                  {profile.networkAccess != null && (
                                    <Badge variant="outline">Net: {networkAccessLabel(profile.networkAccess)}</Badge>
                                  )}
                                  {profile.features?.browserCapabilityJson && <Badge variant="outline">BAS browser session</Badge>}
                                </div>
                                {profile.description && (
                                  <p className="text-muted-foreground">
                                    {profile.description}
                                  </p>
                                )}
                                {browserAccessSummary(profile) && (
                                  <p data-testid="quick-run-browser-access-summary" className="rounded-md border border-border bg-background px-3 py-2 text-xs">
                                    <span className="font-medium">Browser access: </span>{browserAccessSummary(profile)}
                                  </p>
                                )}
                              </div>
                            );
                          })()}
                        </div>
                      )}
                    </div>
                  )}
                  </div>,
                  custom: <div className="mt-4 space-y-4">
                  <RoleSelector
                    catalog={rolePolicyCatalog}
                    value={agentConfig.roleRef}
                    onChange={(roleRef) => setAgentConfig({ ...agentConfig, roleRef })}
                    label="Execution Role"
                    id="quickRunRoleRef"
                    testId={selectors.quickRun.role}
                  />

                  <div className="grid gap-4 grid-cols-2">
                    <div className="space-y-2">
                      <Label htmlFor="maxTurns">Max Turns</Label>
                      <Input
                        id="maxTurns"
                        data-testid={selectors.quickRun.maxTurns}
                        type="number"
                        value={agentConfig.maxTurns}
                        onChange={(e) =>
                          setAgentConfig({
                            ...agentConfig,
                            maxTurns: e.target.value === "" ? "" : parseInt(e.target.value),
                          })
                        }
                        onBlur={() =>
                          setAgentConfig((prev) => ({
                            ...prev,
                            maxTurns:
                              typeof prev.maxTurns === "number" && prev.maxTurns >= 1
                                ? Math.min(prev.maxTurns, 10000)
                                : DEFAULT_MAX_TURNS,
                          }))
                        }
                        min={1}
                        max={10000}
                      />
                    </div>
                    <div className="space-y-2">
                      <Label htmlFor="timeoutMinutes">Timeout (minutes)</Label>
                      <Input
                        id="timeoutMinutes"
                        data-testid={selectors.quickRun.timeoutMinutes}
                        type="number"
                        value={agentConfig.timeoutMinutes}
                        onChange={(e) =>
                          setAgentConfig({
                            ...agentConfig,
                            timeoutMinutes: e.target.value === "" ? "" : parseInt(e.target.value),
                          })
                        }
                        onBlur={() =>
                          setAgentConfig((prev) => ({
                            ...prev,
                            timeoutMinutes:
                              typeof prev.timeoutMinutes === "number" && prev.timeoutMinutes >= 1
                                ? Math.min(prev.timeoutMinutes, 1440)
                                : DEFAULT_TIMEOUT_MINUTES,
                          }))
                        }
                        min={1}
                        max={1440}
                      />
                    </div>
                  </div>

                  <div className="space-y-2">
                  <Label htmlFor="runMode">Run Mode *</Label>
                  <select
                    id="runMode"
                    data-testid={selectors.quickRun.runMode}
                    value={String(agentConfig.runMode)}
                    onChange={(e) =>
                      setAgentConfig({
                        ...agentConfig,
                        runMode: Number(e.target.value) as RunMode,
                      })
                    }
                    className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                  >
                    <option value={RunMode.SANDBOXED}>Sandboxed — normal audit path (recommended)</option>
                    <option value={RunMode.IN_PLACE}>In-place — operator escape hatch (bypasses provenance + review queue)</option>
                  </select>
                  </div>

                  <div className="space-y-2">
                  <Label htmlFor="executionMode">Execution Mode *</Label>
                  <select
                    id="executionMode"
                    value={String(agentConfig.executionMode)}
                    onChange={(e) =>
                      setAgentConfig({
                        ...agentConfig,
                        executionMode: Number(e.target.value) as ExecutionMode,
                      })
                    }
                    className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm"
                  >
                    <option value={ExecutionMode.CODEC_PIPE}>Codec-pipe — agent-manager owns the CLI process (default)</option>
                    <option value={ExecutionMode.INTERACTIVE}>Interactive — real CLI in a live web-console session (in-place runs only)</option>
                  </select>
                  {interactiveProtectedConflict && (
                    <p className="text-xs text-destructive" data-testid="interactive-protected-warning">
                      Interactive execution is not available for sandboxed (protected) runs. Switch Run Mode to In-place, or use Codec-pipe.
                    </p>
                  )}
                  </div>

                  <label className="flex items-center gap-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={agentConfig.skipPermissionPrompt}
                      onChange={(e) =>
                        setAgentConfig({
                          ...agentConfig,
                          skipPermissionPrompt: e.target.checked,
                        })
                      }
                      className="h-4 w-4 rounded border-input"
                    />
                    <span className="text-sm">Skip Permission Prompts</span>
                  </label>

                  <label className="flex items-center gap-2">
                    <span className="text-sm">Network Access</span>
                    <select
                      data-testid={selectors.quickRun.network}
                      value={agentConfig.networkAccess}
                      onChange={(e) =>
                        setAgentConfig({
                          ...agentConfig,
                          networkAccess: e.target.value as "none" | "localhost" | "full",
                        })
                      }
                      className="h-8 rounded border border-input bg-background px-2 text-sm"
                    >
                      <option value="none">None</option>
                      <option value="localhost">Localhost</option>
                      <option value="full">Full</option>
                    </select>
                  </label>

                  <p className="rounded-md border border-border p-3 text-xs text-muted-foreground">BAS browser sessions require a saved Agent Manager profile with a BAS permission profile and bounded limits. Choose that profile above, or configure one in Profiles. This quick run’s legacy browser-tool flag does not grant BAS access.</p>

                  <div className="space-y-2">
                    <Label htmlFor="existingSandboxId">Reuse Sandbox ID (optional)</Label>
                    <Input
                      id="existingSandboxId"
                      value={existingSandboxId}
                      onChange={(e) => setExistingSandboxId(e.target.value)}
                      placeholder="UUID of an existing sandbox to reuse"
                    />
                    <p className="text-xs text-muted-foreground">
                      Only applies to sandboxed runs. The sandbox must match the task scope.
                    </p>
                  </div>
                  </div>,
                }}
              />
            </div>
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
                              {profile.features?.browserCapabilityJson && <Badge variant="outline">BAS browser session</Badge>}
                              {profile.extraFlags && Object.entries(profile.extraFlags).map(([rt, flagList]) =>
                                flagList.flags?.map((flag, i) => (
                                  <Badge key={`${rt}-${i}`} variant="outline">{rt}: {flag}</Badge>
                                ))
                              )}
                            </div>
                            {browserAccessSummary(profile) && (
                              <p data-testid="quick-run-browser-access-summary" className="mt-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
                                <span className="font-medium">Browser access: </span>{browserAccessSummary(profile)}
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
