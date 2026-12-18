import { useState, useMemo } from "react";
import {
  Search,
  Loader2,
  AlertCircle,
  Bot,
  Check,
  Wrench,
  Zap,
  FileEdit,
  Shield,
  CheckSquare,
  FileText,
  GitBranch,
  Monitor,
  Package,
  ChevronDown,
} from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Alert } from "@vrooli/react-component-library/Alert/1";
import {
  DialogBody,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogRoot,
  DialogTitle,
} from "@vrooli/react-component-library/Dialog/1";
import {
  SelectableCard,
  CompactSelectableCard,
  type SelectableCardConfig,
} from "../ui/selectable-card";
import { usePipelineInvestigation } from "../../hooks/useInvestigation";
import { createTask } from "../../lib/api";
import {
  InvestigationEffort,
  TaskType as ProtoTaskType,
} from "@vrooli/proto-types/scenario-to-desktop/v1/domain/tasks_pb";
import type { CreateTaskInput } from "../../lib/api/tasks";

// Task type configurations
const TASK_TYPES: SelectableCardConfig[] = [
  {
    id: "investigate",
    name: "Investigate",
    description: "Analyze the failure and report findings",
    icon: Search,
  },
  {
    id: "fix",
    name: "Fix",
    description: "Apply fixes through iterative loop",
    icon: Wrench,
  },
];

// Effort level configurations (for Investigate only)
const EFFORT_LEVELS: SelectableCardConfig[] = [
  {
    id: "checks",
    name: "Checks",
    description: "Quick output verification",
    icon: CheckSquare,
  },
  {
    id: "logs",
    name: "Logs",
    description: "Build log analysis",
    icon: FileText,
  },
  {
    id: "trace",
    name: "Trace",
    description: "Full filesystem inspection",
    icon: GitBranch,
  },
];

// Permission configurations (for Fix only)
const PERMISSIONS: SelectableCardConfig[] = [
  {
    id: "immediate",
    name: "Immediate",
    description: "Rebuild, clear caches",
    icon: Zap,
  },
  {
    id: "permanent",
    name: "Permanent",
    description: "Code/config changes",
    icon: FileEdit,
  },
  {
    id: "prevention",
    name: "Prevention",
    description: "Add validation checks",
    icon: Shield,
  },
];

// Focus configurations (for both)
const FOCUS_AREAS: SelectableCardConfig[] = [
  {
    id: "harness",
    name: "Harness",
    description: "Build pipeline infrastructure",
    icon: Monitor,
  },
  {
    id: "subject",
    name: "Subject",
    description: "Target scenario",
    icon: Package,
  },
];

// Context items that can be included in investigations
const CONTEXT_OPTIONS = [
  {
    key: "task-metadata",
    label: "Task Metadata",
    description: "Task ID, status, and failed stage",
    defaultChecked: true,
    recommended: true,
  },
  {
    key: "error-info",
    label: "Error Information",
    description: "Failed step and error message",
    defaultChecked: true,
    recommended: true,
  },
  {
    key: "pipeline-config",
    label: "Pipeline Configuration",
    description: "Scenario, template, platforms, output path",
    defaultChecked: true,
  },
  {
    key: "pipeline-results",
    label: "Pipeline Results",
    description: "Per-stage results and timing",
    defaultChecked: true,
  },
  {
    key: "build-logs",
    label: "Build Logs",
    description: "Build output and error logs",
    defaultChecked: true,
  },
  {
    key: "generator-connection",
    label: "Generator Connection",
    description: "Local filesystem paths and output locations",
    defaultChecked: true,
  },
  {
    key: "architecture-guide",
    label: "Architecture Guide",
    description: "How desktop builds work",
    defaultChecked: true,
  },
] as const;

type ContextKey = (typeof CONTEXT_OPTIONS)[number]["key"];
type TaskType = "investigate" | "fix";
type EffortLevel = "checks" | "logs" | "trace";
type PermissionType = "immediate" | "permanent" | "prevention";
type FocusType = "harness" | "subject";

interface SpawnAgentButtonProps {
  pipelineId: string;
  disabled?: boolean;
  onTaskStarted?: (taskId: string) => void;
}

export function SpawnAgentButton({
  pipelineId,
  disabled,
  onTaskStarted,
}: SpawnAgentButtonProps) {
  const [showOptions, setShowOptions] = useState(false);
  const [taskType, setTaskType] = useState<TaskType>("investigate");
  const [effortLevel, setEffortLevel] = useState<EffortLevel>("logs");
  const [permissions, setPermissions] = useState<Set<PermissionType>>(
    () => new Set(["immediate"]),
  );
  const [focus, setFocus] = useState<Set<FocusType>>(
    () => new Set(["harness", "subject"]),
  );
  const [note, setNote] = useState("");
  const [selectedContexts, setSelectedContexts] = useState<Set<ContextKey>>(
    () => new Set(CONTEXT_OPTIONS.map((o) => o.key)),
  );
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [isCreating, setIsCreating] = useState(false);
  const [createError, setCreateError] = useState<Error | null>(null);

  const { isAgentAvailable, isAgentLoading, isRunning, activeTaskId, refresh } =
    usePipelineInvestigation(pipelineId);

  // Combined triggering state (from hook or local)
  const isTriggering = isCreating;
  const triggerError = createError;

  // Validation
  const isFormValid = useMemo(() => {
    if (focus.size === 0) return false;
    if (taskType === "fix" && permissions.size === 0) return false;
    return true;
  }, [taskType, permissions, focus]);

  const handleClick = () => {
    if (isRunning) {
      if (activeTaskId) {
        onTaskStarted?.(activeTaskId);
      }
      return;
    }
    setShowOptions(true);
  };

  const handleTrigger = async () => {
    setIsCreating(true);
    setCreateError(null);
    try {
      // Build the task request with all new fields
      const request: CreateTaskInput = {
        taskType:
          taskType === "investigate"
            ? ProtoTaskType.INVESTIGATE
            : ProtoTaskType.FIX,
        focus: {
          harness: focus.has("harness"),
          subject: focus.has("subject"),
        },
        note: note.trim() || undefined,
        includeContexts: Array.from(selectedContexts),
      };

      // Add task-type-specific fields
      if (taskType === "investigate") {
        request.effort = {
          checks: InvestigationEffort.CHECKS,
          logs: InvestigationEffort.LOGS,
          trace: InvestigationEffort.TRACE,
        }[effortLevel];
      } else {
        request.permissions = {
          immediate: permissions.has("immediate"),
          permanent: permissions.has("permanent"),
          prevention: permissions.has("prevention"),
        };
      }

      const task = await createTask(pipelineId, request);
      onTaskStarted?.(task.id);
      refresh(); // Refresh the tasks list
      handleReset();
    } catch (err) {
      setCreateError(err instanceof Error ? err : new Error(String(err)));
    } finally {
      setIsCreating(false);
    }
  };

  const handleReset = () => {
    setShowOptions(false);
    setTaskType("investigate");
    setEffortLevel("logs");
    setPermissions(new Set(["immediate"]));
    setFocus(new Set(["harness", "subject"]));
    setNote("");
    setSelectedContexts(new Set(CONTEXT_OPTIONS.map((o) => o.key)));
    setAdvancedOpen(false);
    setCreateError(null);
  };

  const togglePermission = (perm: PermissionType) => {
    setPermissions((prev) => {
      const next = new Set(prev);
      if (next.has(perm)) {
        next.delete(perm);
      } else {
        next.add(perm);
      }
      return next;
    });
  };

  const toggleFocus = (f: FocusType) => {
    setFocus((prev) => {
      const next = new Set(prev);
      if (next.has(f)) {
        next.delete(f);
      } else {
        next.add(f);
      }
      return next;
    });
  };

  const toggleContext = (key: ContextKey) => {
    setSelectedContexts((prev) => {
      const next = new Set(prev);
      if (next.has(key)) {
        next.delete(key);
      } else {
        next.add(key);
      }
      return next;
    });
  };

  return (
    <>
      {/* Main button */}
      <Button
        variant="outline"
        onClick={handleClick}
        disabled={disabled || isAgentLoading || isTriggering}
       shape="square">
        {isAgentLoading ? (
          <Loader2 className="h-4 w-4 mr-1.5 animate-spin" />
        ) : isRunning ? (
          <Loader2 className="h-4 w-4 mr-1.5 animate-spin text-app-primary" />
        ) : !isAgentAvailable ? (
          <AlertCircle className="h-4 w-4 mr-1.5 text-[color:var(--color-warning-amber-400)]" />
        ) : (
          <Bot className="h-4 w-4 mr-1.5" />
        )}
        {isRunning ? "View Task" : "Spawn Agent"}
      </Button>

      <DialogRoot
        open={showOptions}
        onOpenChange={() => {}}
        closeLabel="Close agent task dialog"
        contentClassName="!w-[95vw] !max-w-2xl !bg-app-surface !border-app-border"
      >
        <DialogContent>
          <DialogHeader onClose={handleReset}>
            <DialogTitle className="flex items-center gap-2">
              <Bot className="h-5 w-5 text-app-primary" /> Spawn Agent
            </DialogTitle>
          </DialogHeader>
          <DialogBody className="px-6 py-4 space-y-6 max-h-[70vh] overflow-y-auto">
                {!isAgentAvailable && (
                  <Alert tone="warning" title="Agent Manager Unavailable" descriptionAs="div" description={<>
                    The agent-manager service is not running. Start it to enable
                    tasks.
                  </>} />
                )}

                {triggerError && (
                  <Alert tone="danger" title="Task Failed" descriptionAs="div" description={<>
                    {triggerError instanceof Error
                      ? triggerError.message
                      : String(triggerError)}
                  </>} />
                )}

                {/* Task Type Selection */}
                <div>
                  <label className="block text-sm font-medium text-[color:var(--color-neutral-slate-300)] mb-3">
                    What should the agent do?
                  </label>
                  <div className="grid grid-cols-2 gap-3">
                    {TASK_TYPES.map((config) => (
                      <SelectableCard
                        key={config.id}
                        config={config}
                        selected={taskType === config.id}
                        onSelect={() => {
                          setTaskType(config.id as TaskType);
                        }}
                        selectionMode="radio"
                      />
                    ))}
                  </div>
                </div>

                {/* Permissions (Fix only) */}
                {taskType === "fix" && (
                  <div>
                    <label className="block text-sm font-medium text-[color:var(--color-neutral-slate-300)] mb-3">
                      What permissions does the agent have?
                    </label>
                    <div className="space-y-2">
                      {PERMISSIONS.map((config) => (
                        <CompactSelectableCard
                          key={config.id}
                          config={config}
                          selected={permissions.has(
                            config.id as PermissionType,
                          )}
                          onSelect={() => {
                            togglePermission(config.id as PermissionType);
                          }}
                          selectionMode="checkbox"
                        />
                      ))}
                    </div>
                    {permissions.size === 0 && (
                      <p className="text-xs text-[color:var(--color-warning-amber-400)] mt-2">
                        Select at least one permission
                      </p>
                    )}
                  </div>
                )}

                {/* Effort Level (Investigate only) */}
                {taskType === "investigate" && (
                  <div>
                    <label className="block text-sm font-medium text-[color:var(--color-neutral-slate-300)] mb-3">
                      Investigation depth
                    </label>
                    <div className="space-y-2">
                      {EFFORT_LEVELS.map((config) => (
                        <CompactSelectableCard
                          key={config.id}
                          config={config}
                          selected={effortLevel === config.id}
                          onSelect={() => {
                            setEffortLevel(config.id as EffortLevel);
                          }}
                          selectionMode="radio"
                        />
                      ))}
                    </div>
                  </div>
                )}

                {/* Focus Areas */}
                <div>
                  <label className="block text-sm font-medium text-[color:var(--color-neutral-slate-300)] mb-3">
                    Where should the agent focus?
                  </label>
                  <div className="grid grid-cols-2 gap-3">
                    {FOCUS_AREAS.map((config) => (
                      <SelectableCard
                        key={config.id}
                        config={config}
                        selected={focus.has(config.id as FocusType)}
                        onSelect={() => {
                          toggleFocus(config.id as FocusType);
                        }}
                        selectionMode="checkbox"
                      />
                    ))}
                  </div>
                  {focus.size === 0 && (
                    <p className="text-xs text-[color:var(--color-warning-amber-400)] mt-2">
                      Select at least one focus area
                    </p>
                  )}
                </div>

                {/* Note */}
                <div>
                  <label className="block text-sm font-medium text-[color:var(--color-neutral-slate-300)] mb-2">
                    Additional Notes
                  </label>
                  <textarea
                    aria-label="Additional notes for agent"
                    value={note}
                    onChange={(e) => {
                      setNote(e.target.value);
                    }}
                    placeholder="E.g., 'The build was working before I updated the dependencies...'"
                    className="w-full px-3 py-2 bg-app-surface-muted border border-[color:var(--color-neutral-slate-600)] rounded-md text-sm text-[color:var(--color-neutral-slate-200)] placeholder:text-[color:var(--color-neutral-slate-500)] resize-none focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)] focus:border-transparent"
                    rows={3}
                  />
                </div>

                {/* Advanced Options (Collapsible) */}
                <div className="border border-app-border rounded-lg">
                  <button
                    type="button"
                    onClick={() => {
                      setAdvancedOpen(!advancedOpen);
                    }}
                    className="w-full flex items-center justify-between px-4 py-3 text-sm text-[color:var(--color-neutral-slate-300)] hover:bg-app-surface-muted/50 transition-colors"
                  >
                    <span>
                      Advanced Options ({selectedContexts.size} contexts
                      selected)
                    </span>
                    <ChevronDown
                      className={`h-4 w-4 transition-transform ${
                        advancedOpen ? "rotate-180" : ""
                      }`}
                    />
                  </button>
                  {advancedOpen && (
                    <div className="px-4 pb-4 space-y-2 border-t border-app-border pt-3">
                      <label className="block text-xs text-app-muted-foreground mb-2">
                        Context to Include
                      </label>
                      {CONTEXT_OPTIONS.map((option) => (
                        <label
                          key={option.key}
                          className={`flex items-center gap-3 p-2 rounded-md cursor-pointer border transition-colors ${
                            selectedContexts.has(option.key)
                              ? "bg-app-surface-muted/70 border-[color:var(--color-primary-blue-500)]/60"
                              : "bg-app-surface border-[color:var(--color-neutral-slate-800)] hover:bg-app-surface-muted/50"
                          }`}
                        >
                          <div className="relative flex items-center justify-center">
                            <input
                              type="checkbox"
                              checked={selectedContexts.has(option.key)}
                              onChange={() => {
                                toggleContext(option.key);
                              }}
                              className="sr-only"
                            />
                            <div
                              className={`w-4 h-4 rounded border flex items-center justify-center transition-colors ${
                                selectedContexts.has(option.key)
                                  ? "bg-[color:var(--color-primary-blue-500)] border-[color:var(--color-primary-blue-500)]"
                                  : "bg-app-surface-muted border-[color:var(--color-neutral-slate-600)]"
                              }`}
                            >
                              {selectedContexts.has(option.key) && (
                                <Check className="h-3 w-3 text-[color:var(--color-contrast-light)]" />
                              )}
                            </div>
                          </div>
                          <div className="flex-1 min-w-0">
                            <div className="flex items-center gap-2">
                              <span className="text-sm text-[color:var(--color-neutral-slate-200)]">
                                {option.label}
                              </span>
                              {"recommended" in option && (
                                <span className="text-[10px] px-1.5 py-0.5 bg-[color:var(--color-primary-blue-500)]/20 text-app-primary rounded">
                                  recommended
                                </span>
                              )}
                            </div>
                            <p className="text-xs text-[color:var(--color-neutral-slate-500)]">
                              {option.description}
                            </p>
                          </div>
                        </label>
                      ))}
                    </div>
                  )}
                </div>
          </DialogBody>
          <DialogFooter>
            <div className="flex items-center justify-end gap-2">
              <Button variant="ghost" onClick={handleReset} shape="square">
                Cancel
              </Button>
              <Button
                onClick={() => void handleTrigger()}
                disabled={!isAgentAvailable || isTriggering || !isFormValid}
                shape="square"
              >
                {isTriggering ? (
                  <>
                    <Loader2 className="h-4 w-4 mr-1.5 animate-spin" />
                    Starting...
                  </>
                ) : (
                  <>
                    <Bot className="h-4 w-4 mr-1.5" />
                    Spawn Agent
                  </>
                )}
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </DialogRoot>
    </>
  );
}
